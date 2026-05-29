"""Tests for feature extractor - validates Bug 7 fix (time-of-day from metric timestamp)"""

import sys
import os
import numpy as np
import pytest
from datetime import datetime

# Add python directory to path
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

from ml.feature_extractor import FeatureExtractor, Metrics, ConnectionState


@pytest.fixture
def extractor():
    return FeatureExtractor()


@pytest.fixture
def sample_metrics():
    """Create sample metrics for 100 data points"""
    return [
        Metrics(
            timestamp=1000.0 + i,
            peer_id="peer1",
            latency_ms=50.0 + i * 0.5,
            throughput_bps=1000000.0,
            packet_loss_pct=0.01,
            error_count=i % 3,
            bytes_sent=1024 * i,
            bytes_recv=2048 * i,
            stream_count=3,
            conn_state=ConnectionState.CONNECTED
        )
        for i in range(100)
    ]


class TestFeatureExtractor:
    def test_feature_dim(self, extractor):
        """Feature dimension should be 15"""
        assert extractor.feature_dim == 15

    def test_extract_returns_correct_shape(self, extractor, sample_metrics):
        """Extract should return array of shape (15,)"""
        features = extractor.extract(sample_metrics)
        assert features.shape == (15,)
        assert features.dtype == np.float32

    def test_extract_empty_history(self, extractor):
        """Empty history should return zeros"""
        features = extractor.extract([])
        assert np.all(features == 0)
        assert features.shape == (15,)

    def test_extract_single_metric(self, extractor):
        """Single metric should work without errors"""
        metrics = [Metrics(
            timestamp=1000.0,
            peer_id="peer1",
            latency_ms=50.0,
            throughput_bps=1e6,
            packet_loss_pct=0.01,
            error_count=0,
            bytes_sent=1024,
            bytes_recv=2048,
            stream_count=3,
            conn_state=ConnectionState.CONNECTED
        )]
        features = extractor.extract(metrics)
        assert features.shape == (15,)
        assert not np.any(np.isnan(features))

    def test_time_of_day_uses_metric_timestamp(self, extractor):
        """Bug 7: Time-of-day features should use metric timestamp, not datetime.now()"""
        # Create metrics at a known timestamp (epoch = midnight UTC, Jan 1 1970)
        # timestamp 43200 = noon UTC (12:00)
        noon_timestamp = 43200.0
        metrics = [Metrics(
            timestamp=noon_timestamp,
            peer_id="peer1",
            latency_ms=50.0,
            throughput_bps=1e6,
            packet_loss_pct=0.01,
            error_count=0,
            bytes_sent=1024,
            bytes_recv=2048,
            stream_count=3,
            conn_state=ConnectionState.CONNECTED
        )]
        features = extractor.extract(metrics)

        # Feature indices 12 and 13 are hour_sin and hour_cos
        hour = datetime.fromtimestamp(noon_timestamp).hour
        expected_sin = np.sin(2 * np.pi * hour / 24)
        expected_cos = np.cos(2 * np.pi * hour / 24)

        assert abs(features[12] - expected_sin) < 1e-5, \
            f"hour_sin should be based on metric timestamp, got {features[12]}, expected {expected_sin}"
        assert abs(features[13] - expected_cos) < 1e-5, \
            f"hour_cos should be based on metric timestamp, got {features[13]}, expected {expected_cos}"

    def test_latency_features(self, extractor, sample_metrics):
        """Latency features should be computed correctly"""
        features = extractor.extract(sample_metrics)
        latencies = [m.latency_ms for m in sample_metrics]

        # Feature 0: mean latency
        assert abs(features[0] - np.mean(latencies)) < 1e-3

        # Feature 1: std latency
        assert abs(features[1] - np.std(latencies)) < 1e-3

    def test_connection_duration(self, extractor, sample_metrics):
        """Connection duration should be last - first timestamp"""
        features = extractor.extract(sample_metrics)
        expected_duration = sample_metrics[-1].timestamp - sample_metrics[0].timestamp
        assert abs(features[14] - expected_duration) < 1e-3

    def test_state_changes_counting(self, extractor):
        """State changes should be counted correctly"""
        metrics = [
            Metrics(timestamp=1000.0+i, peer_id="p", latency_ms=50, throughput_bps=1e6,
                    packet_loss_pct=0, error_count=0, bytes_sent=0, bytes_recv=0,
                    stream_count=1, conn_state=state)
            for i, state in enumerate([
                ConnectionState.CONNECTED,
                ConnectionState.CONNECTED,
                ConnectionState.DISCONNECTING,  # change 1
                ConnectionState.DISCONNECTED,    # change 2
                ConnectionState.CONNECTING,      # change 3
                ConnectionState.CONNECTED,       # change 4
            ])
        ]
        features = extractor.extract(metrics)
        # Feature 8 = state_changes
        assert features[8] == 4.0

    def test_feature_names_match_count(self, extractor):
        """Feature names should match feature dimension"""
        names = extractor.get_feature_names()
        assert len(names) == extractor.feature_dim

    def test_no_nan_or_inf(self, extractor, sample_metrics):
        """Features should never be NaN or Inf"""
        features = extractor.extract(sample_metrics)
        assert not np.any(np.isnan(features)), f"Features contain NaN: {features}"
        assert not np.any(np.isinf(features)), f"Features contain Inf: {features}"
