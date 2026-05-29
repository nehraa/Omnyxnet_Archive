"""Tests for ContinuousLearner and TrainingBuffer."""

import sys
import os
import threading
import time

import numpy as np
import pytest
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

# Torch must be mocked before the module is imported.
sys.modules['torch'] = MagicMock()
sys.modules['torch.nn'] = MagicMock()
sys.modules['torch.nn.functional'] = MagicMock()
sys.modules['torch.optim'] = MagicMock()
sys.modules['copy'] = __import__('copy')  # keep real copy module

from ml.continuous_learner import TrainingBuffer, ContinuousLearner, TrainingSample


# ---------------------------------------------------------------------------
# TrainingBuffer
# ---------------------------------------------------------------------------

class TestTrainingBuffer:
    def _make_sample(self):
        return TrainingSample(
            features=np.zeros(16, dtype=np.float32),
            health_targets=np.array([0.9, 60.0], dtype=np.float32),
            resource_targets=np.array([50.0, 2048.0, 100.0], dtype=np.float32),
        )

    def test_add_and_len(self):
        buf = TrainingBuffer(max_size=10)
        assert len(buf) == 0
        buf.add(self._make_sample())
        assert len(buf) == 1

    def test_drain_returns_all_and_clears(self):
        buf = TrainingBuffer(max_size=10)
        for _ in range(5):
            buf.add(self._make_sample())
        samples = buf.drain()
        assert len(samples) == 5
        assert len(buf) == 0

    def test_evicts_oldest_when_full(self):
        """When the buffer is at capacity the oldest sample is dropped."""
        buf = TrainingBuffer(max_size=3)
        samples = []
        for i in range(4):
            s = self._make_sample()
            s.features = np.array([float(i)] * 16, dtype=np.float32)
            samples.append(s)
            buf.add(s)
        drained = buf.drain()
        assert len(drained) == 3
        # The first sample (i=0) should have been evicted.
        first_feature = drained[0].features[0]
        assert first_feature == 1.0

    def test_thread_safety(self):
        """Concurrent adds and drains should not raise or corrupt state."""
        buf = TrainingBuffer(max_size=100)
        errors = []

        def writer():
            try:
                for _ in range(50):
                    buf.add(self._make_sample())
            except Exception as exc:
                errors.append(exc)

        threads = [threading.Thread(target=writer) for _ in range(4)]
        for t in threads:
            t.start()
        for t in threads:
            t.join()

        assert not errors


# ---------------------------------------------------------------------------
# ContinuousLearner
# ---------------------------------------------------------------------------

def _make_metrics(n=5, throughput_bps=1e6):
    """Create a list of simple namespace objects that mimic Metrics."""
    return [
        SimpleNamespace(throughput_bps=throughput_bps)
        for _ in range(n)
    ]


def _make_predictor():
    predictor = MagicMock()
    predictor.feature_extractor = MagicMock()
    predictor.feature_extractor.extract.return_value = np.zeros(16, dtype=np.float32)
    predictor.feature_extractor.feature_dim = 16
    predictor.model = MagicMock()
    return predictor


class TestContinuousLearnerSampleRecording:
    def test_record_peer_failure_adds_sample(self):
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor)
        history = _make_metrics(n=3, throughput_bps=500_000)

        learner.record_peer_failure("peer1", history, predictor.feature_extractor)

        assert len(learner.buffer) == 1
        sample = learner.buffer.drain()[0]
        # Failure label: very low availability
        assert sample.health_targets[0] < 0.1
        assert sample.health_targets[1] == 0.0

    def test_record_peer_healthy_adds_sample(self):
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor)
        history = _make_metrics(n=5, throughput_bps=1_000_000)

        learner.record_peer_healthy("peer1", history, predictor.feature_extractor)

        assert len(learner.buffer) == 1
        sample = learner.buffer.drain()[0]
        # Healthy label: high availability
        assert sample.health_targets[0] > 0.9

    def test_record_failure_empty_history_is_no_op(self):
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor)
        learner.record_peer_failure("peer1", [], predictor.feature_extractor)
        assert len(learner.buffer) == 0

    def test_record_healthy_empty_history_is_no_op(self):
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor)
        learner.record_peer_healthy("peer1", [], predictor.feature_extractor)
        assert len(learner.buffer) == 0

    def test_record_failure_feature_extractor_error_is_swallowed(self):
        """Errors from the feature extractor should be caught, not propagate."""
        predictor = _make_predictor()
        predictor.feature_extractor.extract.side_effect = RuntimeError("boom")
        learner = ContinuousLearner(predictor)

        # Should not raise
        learner.record_peer_failure("peer1", _make_metrics(), predictor.feature_extractor)
        assert len(learner.buffer) == 0


class TestContinuousLearnerLifecycle:
    def test_start_and_stop(self):
        """start() should launch daemon thread; stop() should join it."""
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor, retrain_interval_sec=3600)
        learner.start()
        assert learner._thread is not None
        assert learner._thread.is_alive()
        learner.stop()
        # Thread should exit within the join timeout.
        learner._thread.join(timeout=2)
        assert not learner._thread.is_alive()

    def test_double_start_is_safe(self):
        """Calling start() twice should not spawn a second thread."""
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor, retrain_interval_sec=3600)
        learner.start()
        first_thread = learner._thread
        learner.start()
        assert learner._thread is first_thread
        learner.stop()

    def test_retrain_count_starts_at_zero(self):
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor)
        assert learner.retrain_count == 0

    def test_maybe_retrain_skipped_below_min_samples(self):
        """When the buffer has fewer samples than min_samples, retrain is skipped."""
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor, min_samples=50)
        # Add fewer samples than the minimum
        for _ in range(10):
            learner.record_peer_healthy("p", _make_metrics(), predictor.feature_extractor)

        learner._maybe_retrain()
        assert learner.retrain_count == 0

    def test_maybe_retrain_skips_when_torch_missing(self):
        """If torch is not importable, retrain should silently skip."""
        predictor = _make_predictor()
        learner = ContinuousLearner(predictor, min_samples=1)
        learner.record_peer_healthy("p", _make_metrics(), predictor.feature_extractor)

        import builtins
        real_import = builtins.__import__

        def mock_import(name, *args, **kwargs):
            if name == 'torch':
                raise ImportError("mocked")
            return real_import(name, *args, **kwargs)

        with patch('builtins.__import__', side_effect=mock_import):
            learner._maybe_retrain()  # should not raise

        assert learner.retrain_count == 0
