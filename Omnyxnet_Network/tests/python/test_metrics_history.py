"""Tests for metrics history"""

import sys
import os
import time
import pytest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

from ml.metrics_history import MetricsHistory
from ml.feature_extractor import Metrics, ConnectionState


def make_metric(peer_id="peer1", timestamp=None):
    """Helper to create a Metrics instance"""
    return Metrics(
        timestamp=timestamp or time.time(),
        peer_id=peer_id,
        latency_ms=50.0,
        throughput_bps=1e6,
        packet_loss_pct=0.01,
        error_count=0,
        bytes_sent=1024,
        bytes_recv=2048,
        stream_count=3,
        conn_state=ConnectionState.CONNECTED
    )


class TestMetricsHistory:
    def test_add_and_get(self):
        history = MetricsHistory(max_history_minutes=60)
        m = make_metric("peer1")
        history.add_metrics(m)

        result = history.get_history("peer1")
        assert len(result) == 1
        assert result[0].peer_id == "peer1"

    def test_get_nonexistent_peer(self):
        history = MetricsHistory()
        result = history.get_history("nonexistent")
        assert result == []

    def test_remove_peer(self):
        history = MetricsHistory()
        history.add_metrics(make_metric("peer1"))
        history.remove_peer("peer1")
        assert history.get_history("peer1") == []

    def test_get_all_peer_ids(self):
        history = MetricsHistory()
        history.add_metrics(make_metric("peer1"))
        history.add_metrics(make_metric("peer2"))
        history.add_metrics(make_metric("peer3"))

        peer_ids = history.get_all_peer_ids()
        assert set(peer_ids) == {"peer1", "peer2", "peer3"}

    def test_total_metrics_count(self):
        history = MetricsHistory()
        for i in range(10):
            history.add_metrics(make_metric("peer1"))
        for i in range(5):
            history.add_metrics(make_metric("peer2"))

        assert history.get_total_metrics_count() == 15

    def test_trim_old_metrics(self):
        history = MetricsHistory(max_history_minutes=1)

        # Add old metric (2 minutes ago)
        old_metric = make_metric("peer1", timestamp=time.time() - 120)
        history.add_metrics(old_metric)

        # Add recent metric
        recent_metric = make_metric("peer1", timestamp=time.time())
        history.add_metrics(recent_metric)

        # Only recent metric should remain
        result = history.get_history("peer1", minutes=60)
        assert len(result) == 1

    def test_trim_all(self):
        history = MetricsHistory(max_history_minutes=1)

        # Add old metrics
        for i in range(5):
            history.add_metrics(make_metric("peer1", timestamp=time.time() - 120))
        history.add_metrics(make_metric("peer1", timestamp=time.time()))

        history.trim_all()
        result = history.get_history("peer1", minutes=60)
        assert len(result) == 1

    def test_remove_peer_cleans_history(self):
        """Removing a peer should fully clean up history"""
        history = MetricsHistory()
        for i in range(10):
            history.add_metrics(make_metric("peer1"))

        history.remove_peer("peer1")
        assert "peer1" not in history.get_all_peer_ids()
        assert history.get_total_metrics_count() == 0
