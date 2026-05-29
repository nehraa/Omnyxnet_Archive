"""Tests for peer pool manager"""

import sys
import os
import pytest
from types import SimpleNamespace
from unittest.mock import AsyncMock, MagicMock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

# Mock torch before importing anything that depends on it
sys.modules['torch'] = MagicMock()
sys.modules['torch.nn'] = MagicMock()
sys.modules['torch.nn.functional'] = MagicMock()

from ml.peer_pool_manager import PeerPoolManager


class TestPeerPoolManager:
    def test_add_peer(self):
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")
        assert "peer1" in mgr.active_peers
        assert mgr.get_current_peer_count() == 1

    def test_remove_peer(self):
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")
        mgr.remove_peer("peer1")
        assert "peer1" not in mgr.active_peers
        assert mgr.get_current_peer_count() == 0

    def test_remove_nonexistent_peer(self):
        """Removing a peer that doesn't exist should not raise"""
        mgr = PeerPoolManager(target_count=20)
        mgr.remove_peer("nonexistent")  # Should not raise

    def test_set_target_peer_count(self):
        mgr = PeerPoolManager(target_count=20)
        mgr.set_target_peer_count(50)
        assert mgr.target_count == 50

    def test_get_peer_health_none(self):
        """Getting health for non-predicted peer should return None"""
        mgr = PeerPoolManager(target_count=20)
        result = mgr.get_peer_health("unknown")
        assert result is None

    def test_get_all_health_predictions_empty(self):
        mgr = PeerPoolManager(target_count=20)
        predictions = mgr.get_all_health_predictions()
        assert predictions == {}

    def test_multiple_peers(self):
        mgr = PeerPoolManager(target_count=20)
        for i in range(10):
            mgr.add_peer(f"peer{i}")
        assert mgr.get_current_peer_count() == 10

    def test_duplicate_add(self):
        """Adding same peer twice should not duplicate"""
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")
        mgr.add_peer("peer1")
        assert mgr.get_current_peer_count() == 1

    @pytest.mark.asyncio
    async def test_check_peer_health_tracks_churn_and_requests_discovery(self):
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")

        metrics_history = MagicMock()
        metrics_history.get_history.return_value = [object()]
        predictor = MagicMock()
        predictor.predict_batch.return_value = {
            "peer1": SimpleNamespace(availability_probability=0.4, predicted_uptime_minutes=3.0)
        }
        go_interface = AsyncMock()
        mgr.set_dependencies(metrics_history=metrics_history, predictor=predictor, go_interface=go_interface)

        await mgr.check_peer_health()

        assert "peer1" in mgr.get_all_churn_risk_scores()
        go_interface.initiate_discovery.assert_awaited_once_with(1)
        go_interface.disconnect_peer.assert_not_awaited()

    @pytest.mark.asyncio
    async def test_check_peer_health_disconnects_high_risk_peer(self):
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")

        metrics_history = MagicMock()
        metrics_history.get_history.return_value = [object()]
        predictor = MagicMock()
        predictor.predict_batch.return_value = {
            "peer1": SimpleNamespace(availability_probability=0.1, predicted_uptime_minutes=1.0)
        }
        go_interface = AsyncMock()
        mgr.set_dependencies(metrics_history=metrics_history, predictor=predictor, go_interface=go_interface)

        await mgr.check_peer_health()

        go_interface.initiate_discovery.assert_awaited_once_with(1)
        go_interface.disconnect_peer.assert_awaited_once_with("peer1")

    @pytest.mark.asyncio
    async def test_check_peer_health_clears_stale_predictions_without_metrics(self):
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")
        mgr.health_predictions = {"peer1": SimpleNamespace()}
        mgr.churn_risk_scores = {"peer1": 0.9}

        metrics_history = MagicMock()
        metrics_history.get_history.return_value = []
        predictor = MagicMock()
        go_interface = AsyncMock()
        mgr.set_dependencies(metrics_history=metrics_history, predictor=predictor, go_interface=go_interface)

        await mgr.check_peer_health()

        assert mgr.get_all_health_predictions() == {}
        assert mgr.get_all_churn_risk_scores() == {}
        go_interface.initiate_discovery.assert_not_awaited()
        go_interface.disconnect_peer.assert_not_awaited()

    @pytest.mark.asyncio
    async def test_check_peer_health_populates_resource_predictions(self):
        """check_peer_health() should store resource predictions returned by predict_resources_batch."""
        mgr = PeerPoolManager(target_count=20)
        mgr.add_peer("peer1")

        fake_resource = SimpleNamespace(
            peer_id="peer1",
            cpu_available_pct=50.0,
            memory_available_mb=2048.0,
            bandwidth_available_mbps=100.0,
        )
        metrics_history = MagicMock()
        metrics_history.get_history.return_value = [object()]
        predictor = MagicMock()
        predictor.predict_batch.return_value = {
            "peer1": SimpleNamespace(availability_probability=0.9, predicted_uptime_minutes=60.0)
        }
        predictor.predict_resources_batch.return_value = {"peer1": fake_resource}
        go_interface = AsyncMock()
        mgr.set_dependencies(metrics_history=metrics_history, predictor=predictor, go_interface=go_interface)

        await mgr.check_peer_health()

        resource_preds = mgr.get_all_resource_predictions()
        assert "peer1" in resource_preds
        assert resource_preds["peer1"].cpu_available_pct == 50.0


class TestRegionBalancing:
    """Tests for latency-bucketed region classification and distribution."""

    def test_classify_region_local(self):
        assert PeerPoolManager._classify_region(10.0) == "local"
        assert PeerPoolManager._classify_region(49.9) == "local"

    def test_classify_region_regional(self):
        assert PeerPoolManager._classify_region(50.0) == "regional"
        assert PeerPoolManager._classify_region(149.9) == "regional"

    def test_classify_region_global(self):
        assert PeerPoolManager._classify_region(150.0) == "global"
        assert PeerPoolManager._classify_region(300.0) == "global"

    def test_register_peer_region(self):
        mgr = PeerPoolManager()
        mgr.add_peer("peer1")
        mgr.register_peer_region("peer1", latency_ms=30.0)
        assert mgr.peer_regions["peer1"] == "local"

    def test_get_region_distribution_empty(self):
        mgr = PeerPoolManager()
        dist = mgr.get_region_distribution()
        assert dist == {"local": 0, "regional": 0, "global": 0}

    def test_get_region_distribution_counts(self):
        mgr = PeerPoolManager()
        for i, (pid, ms) in enumerate([
            ("p1", 10.0),   # local
            ("p2", 80.0),   # regional
            ("p3", 200.0),  # global
            ("p4", 20.0),   # local
        ]):
            mgr.add_peer(pid)
            mgr.register_peer_region(pid, ms)

        dist = mgr.get_region_distribution()
        assert dist["local"] == 2
        assert dist["regional"] == 1
        assert dist["global"] == 1

    def test_get_region_distribution_ignores_inactive_peers(self):
        """Peers removed from active_peers should not appear in the distribution."""
        mgr = PeerPoolManager()
        mgr.add_peer("peer1")
        mgr.register_peer_region("peer1", 10.0)
        mgr.remove_peer("peer1")

        dist = mgr.get_region_distribution()
        assert dist["local"] == 0

    def test_remove_peer_clears_region(self):
        mgr = PeerPoolManager()
        mgr.add_peer("peer1")
        mgr.register_peer_region("peer1", 10.0)
        mgr.remove_peer("peer1")
        assert "peer1" not in mgr.peer_regions

    def test_underrepresented_region_count_empty_pool(self):
        """With no peers the count should be 0 (no-op)."""
        mgr = PeerPoolManager(target_count=20)
        assert mgr._underrepresented_region_count() == 0

    def test_underrepresented_region_count_all_one_region(self):
        """All peers in one region means the other two are underrepresented."""
        mgr = PeerPoolManager(target_count=10)
        for i in range(10):
            mgr.add_peer(f"p{i}")
            mgr.register_peer_region(f"p{i}", 10.0)  # all local

        needed = mgr._underrepresented_region_count()
        # regional and global targets are > 0, so needed > 0
        assert needed > 0


class TestGetPeersWithResources:
    """Tests for resource-filtered peer listing."""

    def _make_ra(self, peer_id, cpu=50.0, mem=2048.0, bw=100.0):
        return SimpleNamespace(
            peer_id=peer_id,
            cpu_available_pct=cpu,
            memory_available_mb=mem,
            bandwidth_available_mbps=bw,
        )

    def test_returns_all_when_no_thresholds(self):
        mgr = PeerPoolManager()
        mgr.resource_predictions = {
            "p1": self._make_ra("p1"),
            "p2": self._make_ra("p2"),
        }
        result = mgr.get_peers_with_resources()
        assert len(result) == 2

    def test_filters_by_cpu(self):
        mgr = PeerPoolManager()
        mgr.resource_predictions = {
            "p1": self._make_ra("p1", cpu=10.0),
            "p2": self._make_ra("p2", cpu=60.0),
        }
        result = mgr.get_peers_with_resources(min_cpu_pct=30.0)
        assert len(result) == 1
        assert result[0].peer_id == "p2"

    def test_filters_by_memory(self):
        mgr = PeerPoolManager()
        mgr.resource_predictions = {
            "p1": self._make_ra("p1", mem=512.0),
            "p2": self._make_ra("p2", mem=4096.0),
        }
        result = mgr.get_peers_with_resources(min_memory_mb=1024.0)
        assert len(result) == 1
        assert result[0].peer_id == "p2"

    def test_filters_by_bandwidth(self):
        mgr = PeerPoolManager()
        mgr.resource_predictions = {
            "p1": self._make_ra("p1", bw=5.0),
            "p2": self._make_ra("p2", bw=50.0),
        }
        result = mgr.get_peers_with_resources(min_bandwidth_mbps=10.0)
        assert len(result) == 1
        assert result[0].peer_id == "p2"

    def test_sorted_descending_by_cpu(self):
        mgr = PeerPoolManager()
        mgr.resource_predictions = {
            "p1": self._make_ra("p1", cpu=30.0),
            "p2": self._make_ra("p2", cpu=80.0),
            "p3": self._make_ra("p3", cpu=55.0),
        }
        result = mgr.get_peers_with_resources()
        cpus = [r.cpu_available_pct for r in result]
        assert cpus == sorted(cpus, reverse=True)

    def test_returns_empty_when_none_qualify(self):
        mgr = PeerPoolManager()
        mgr.resource_predictions = {
            "p1": self._make_ra("p1", cpu=5.0),
        }
        result = mgr.get_peers_with_resources(min_cpu_pct=50.0)
        assert result == []

    def test_returns_empty_when_no_predictions(self):
        mgr = PeerPoolManager()
        result = mgr.get_peers_with_resources()
        assert result == []
