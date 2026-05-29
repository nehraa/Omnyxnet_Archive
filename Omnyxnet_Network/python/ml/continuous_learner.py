"""
Continuous learning for the BitNet predictor.

Collects labeled training samples from real peer behavior (peer failures and
healthy connections) and periodically retrains the model in a background thread
without interrupting live predictions.
"""

import logging
import os
import threading
import time
from dataclasses import dataclass, field
from typing import List, Optional

import numpy as np

logger = logging.getLogger(__name__)

# Number of fine-tuning epochs per retraining run.  Kept small so the
# background thread completes quickly without starving other processes.
_FINETUNE_EPOCHS = 5

# Mini-batch size used during fine-tuning.  32 balances memory usage and
# gradient quality for the small datasets typical in online learning.
_FINETUNE_BATCH_SIZE = 32

# Default confidence score assigned to batch resource predictions.
_RESOURCE_BATCH_CONFIDENCE = 0.8


@dataclass
class TrainingSample:
    """A single labeled training example derived from real peer behavior."""
    features: np.ndarray  # shape (feature_dim,)
    # Health targets: [availability_probability, uptime_minutes]
    health_targets: np.ndarray  # shape (2,)
    # Resource targets: [cpu_pct, memory_mb, bandwidth_mbps]
    resource_targets: np.ndarray  # shape (3,)
    timestamp: float = field(default_factory=time.time)


class TrainingBuffer:
    """Thread-safe ring buffer of labelled training samples."""

    def __init__(self, max_size: int = 2000):
        self._max_size = max_size
        self._samples: List[TrainingSample] = []
        self._lock = threading.Lock()

    def add(self, sample: TrainingSample) -> None:
        """Add a sample, evicting the oldest entry when the buffer is full."""
        with self._lock:
            if len(self._samples) >= self._max_size:
                self._samples.pop(0)
            self._samples.append(sample)

    def drain(self) -> List[TrainingSample]:
        """Return all samples and clear the buffer."""
        with self._lock:
            samples = list(self._samples)
            self._samples.clear()
            return samples

    def __len__(self) -> int:
        with self._lock:
            return len(self._samples)


class ContinuousLearner:
    """Retrains the BitNet predictor periodically using collected peer samples.

    The retraining loop runs in a daemon thread so it never blocks the asyncio
    event loop that handles live predictions and metric processing.

    Usage::

        learner = ContinuousLearner(predictor, retrain_interval_sec=1800)
        learner.start()

        # As peers disconnect (failure examples):
        learner.record_peer_failure(peer_id, metrics_history, predictor.feature_extractor)

        # As peers remain healthy (positive examples):
        learner.record_peer_healthy(peer_id, metrics_history, predictor.feature_extractor,
                                    uptime_minutes=10.0)
    """

    def __init__(
        self,
        predictor,  # BitNetPredictor – avoid circular import by not type-annotating
        retrain_interval_sec: float = 1800.0,
        min_samples: int = 50,
        max_buffer_size: int = 2000,
        model_save_path: Optional[str] = None,
    ):
        self.predictor = predictor
        self.retrain_interval_sec = retrain_interval_sec
        self.min_samples = min_samples
        self.model_save_path = model_save_path
        self.buffer = TrainingBuffer(max_size=max_buffer_size)

        self._thread: Optional[threading.Thread] = None
        self._stop_event = threading.Event()
        self._retrain_count = 0

    # ------------------------------------------------------------------
    # Public API
    # ------------------------------------------------------------------

    def start(self) -> None:
        """Start the background retraining thread."""
        if self._thread and self._thread.is_alive():
            return
        self._stop_event.clear()
        self._thread = threading.Thread(
            target=self._retrain_loop, daemon=True, name="ContinuousLearner"
        )
        self._thread.start()
        logger.info(
            "ContinuousLearner started (interval=%.0fs, min_samples=%d)",
            self.retrain_interval_sec,
            self.min_samples,
        )

    def stop(self) -> None:
        """Signal the background thread to exit and wait for it."""
        self._stop_event.set()
        if self._thread:
            self._thread.join(timeout=5)

    def record_peer_failure(self, peer_id: str, metrics_history, feature_extractor) -> None:
        """Label the peer's recent metrics as a failure example.

        Args:
            peer_id: Identifier of the failing peer.
            metrics_history: Recent Metrics objects for the peer.
            feature_extractor: FeatureExtractor instance to convert metrics to features.
        """
        if not metrics_history:
            return
        try:
            features = feature_extractor.extract(metrics_history)
            # Label: near-zero availability, zero uptime
            health_targets = np.array([0.05, 0.0], dtype=np.float32)
            # Resources: estimate from last observed throughput
            last = metrics_history[-1]
            bw_mbps = last.throughput_bps / 1e6
            resource_targets = np.array([5.0, 128.0, bw_mbps], dtype=np.float32)
            sample = TrainingSample(
                features=features,
                health_targets=health_targets,
                resource_targets=resource_targets,
            )
            self.buffer.add(sample)
            logger.debug("Recorded failure sample for peer %s", peer_id)
        except Exception as exc:  # pragma: no cover
            logger.warning("Failed to record failure sample for %s: %s", peer_id, exc)

    def record_peer_healthy(
        self,
        peer_id: str,
        metrics_history,
        feature_extractor,
        uptime_minutes: float = 60.0,
    ) -> None:
        """Label the peer's recent metrics as a healthy example.

        Args:
            peer_id: Identifier of the healthy peer.
            metrics_history: Recent Metrics objects for the peer.
            feature_extractor: FeatureExtractor instance.
            uptime_minutes: Observed uptime to use as the uptime label.
        """
        if not metrics_history:
            return
        try:
            features = feature_extractor.extract(metrics_history)
            # Label: high availability, long uptime
            health_targets = np.array([0.95, float(uptime_minutes)], dtype=np.float32)
            # Resources: estimate from average throughput
            avg_bw = sum(m.throughput_bps for m in metrics_history) / len(metrics_history)
            bw_mbps = avg_bw / 1e6
            resource_targets = np.array([60.0, 4096.0, bw_mbps], dtype=np.float32)
            sample = TrainingSample(
                features=features,
                health_targets=health_targets,
                resource_targets=resource_targets,
            )
            self.buffer.add(sample)
            logger.debug("Recorded healthy sample for peer %s", peer_id)
        except Exception as exc:  # pragma: no cover
            logger.warning("Failed to record healthy sample for %s: %s", peer_id, exc)

    @property
    def retrain_count(self) -> int:
        """Number of successful retraining runs completed."""
        return self._retrain_count

    # ------------------------------------------------------------------
    # Internal helpers
    # ------------------------------------------------------------------

    def _retrain_loop(self) -> None:
        """Periodically retrain the model when enough samples are available."""
        while not self._stop_event.wait(timeout=self.retrain_interval_sec):
            try:
                self._maybe_retrain()
            except Exception as exc:  # pragma: no cover
                logger.error("ContinuousLearner retrain error: %s", exc)

    def _maybe_retrain(self) -> None:
        """Retrain if the buffer contains enough samples."""
        n = len(self.buffer)
        if n < self.min_samples:
            logger.debug("Not enough samples to retrain (%d / %d)", n, self.min_samples)
            return

        samples = self.buffer.drain()
        if not samples:
            return

        logger.info("Starting background retraining with %d samples", len(samples))
        try:
            import torch
            import torch.nn as nn
            import torch.optim as optim

            # Build tensors from collected samples
            X = torch.tensor(
                np.stack([s.features for s in samples]), dtype=torch.float32
            )
            Y_health = torch.tensor(
                np.stack([s.health_targets for s in samples]), dtype=torch.float32
            )
            Y_resource = torch.tensor(
                np.stack([s.resource_targets for s in samples]), dtype=torch.float32
            )

            # Clone the current model weights so we can train without disrupting
            # live predictions (the predictor.model is still used for inference).
            import copy
            student = copy.deepcopy(self.predictor.model)
            student.train()

            optimizer = optim.Adam(student.parameters(), lr=1e-3)
            criterion = nn.MSELoss()

            for _ in range(_FINETUNE_EPOCHS):
                perm = torch.randperm(X.size(0))
                for i in range(0, X.size(0), _FINETUNE_BATCH_SIZE):
                    idx = perm[i : i + _FINETUNE_BATCH_SIZE]
                    out = student(X[idx])
                    pred_health = torch.stack(
                        [out["availability_probability"], out["predicted_uptime_minutes"]], dim=1
                    )
                    pred_resource = torch.stack(
                        [
                            out["cpu_available_pct"],
                            out["memory_available_mb"],
                            out["bandwidth_available_mbps"],
                        ],
                        dim=1,
                    )
                    loss = criterion(pred_health, Y_health[idx]) + criterion(
                        pred_resource, Y_resource[idx]
                    )
                    optimizer.zero_grad()
                    loss.backward()
                    optimizer.step()

            # Atomically swap the new weights into the live predictor
            student.eval()
            student.quantize_for_inference()
            self.predictor.model.load_state_dict(student.state_dict())

            self._retrain_count += 1
            logger.info(
                "Background retraining complete (run #%d, samples=%d)",
                self._retrain_count,
                len(samples),
            )

            # Persist the updated model if a path is configured
            if self.model_save_path:
                try:
                    os.makedirs(os.path.dirname(self.model_save_path) or ".", exist_ok=True)
                    torch.save(
                        {
                            "model_state_dict": self.predictor.model.state_dict(),
                            "feature_dim": self.predictor.feature_extractor.feature_dim,
                        },
                        self.model_save_path,
                    )
                    logger.info("Model saved to %s", self.model_save_path)
                except Exception as save_exc:  # pragma: no cover
                    logger.warning("Failed to save model: %s", save_exc)

        except ImportError:
            logger.warning(
                "PyTorch not available; skipping continuous learning retraining"
            )
        except Exception as exc:  # pragma: no cover
            logger.error("Retraining failed: %s", exc)
