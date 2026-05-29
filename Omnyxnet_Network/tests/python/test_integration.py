"""Integration tests for Go-Python Cap'n Proto communication."""

import asyncio
import os
import socket
import struct
import sys
import tempfile
import threading
import time
from unittest.mock import AsyncMock, MagicMock

import pytest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

from capnproto.comm import MetricsReceiver, ControlSender, GoInterface, network_ml_schema as _network_ml
from ml.feature_extractor import Metrics, ConnectionState


def _make_metrics_frame(peer_id="peer1", conn_state=1, timestamp=1000.0) -> bytes:
    msg = _network_ml.MetricsEvent.new_message()
    m = msg.init('metrics')
    m.timestamp = int(timestamp)
    m.peerId = peer_id
    m.latencyMs = 50.0
    m.throughputBps = 1_000_000.0
    m.packetLossPct = 0.01
    m.errorCount = 0
    m.bytesSent = 1024
    m.bytesRecv = 2048
    m.streamCount = 3
    m.connState = conn_state
    return msg.to_bytes()


class TestConnectionStateFromInt:
    """Test ConnectionState.from_int() method"""

    def test_valid_values(self):
        assert ConnectionState.from_int(0) == ConnectionState.CONNECTING
        assert ConnectionState.from_int(1) == ConnectionState.CONNECTED
        assert ConnectionState.from_int(2) == ConnectionState.DISCONNECTING
        assert ConnectionState.from_int(3) == ConnectionState.DISCONNECTED
        assert ConnectionState.from_int(4) == ConnectionState.ERROR

    def test_invalid_values_default_to_connected(self):
        assert ConnectionState.from_int(99) == ConnectionState.CONNECTED
        assert ConnectionState.from_int(-1) == ConnectionState.CONNECTED
        assert ConnectionState.from_int(255) == ConnectionState.CONNECTED


class TestMetricsReceiverCapnProtoIntegration:
    """Integration tests for Cap'n Proto metrics decoding."""

    @pytest.mark.asyncio
    async def test_process_valid_metrics_message(self):
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def callback(metrics):
            received.append(metrics)

        receiver.callback = callback

        await receiver._process_capnp_message(
            _make_metrics_frame(peer_id="peer1", conn_state=1, timestamp=1000.0)
        )

        assert len(received) == 1
        m = received[0]
        assert m.peer_id == "peer1"
        assert m.timestamp == 1000.0
        assert m.latency_ms == 50.0
        assert m.throughput_bps == 1_000_000.0
        assert m.conn_state == ConnectionState.CONNECTED

    @pytest.mark.asyncio
    async def test_process_peer_death_notification(self):
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def callback(metrics):
            received.append(metrics)

        receiver.callback = callback

        msg = _network_ml.MetricsEvent.new_message()
        d = msg.init('peerDeath')
        d.peerId = "peer1"
        d.reason = "peer_disconnected"
        d.timestamp = 9999

        # Death notification should not invoke callback
        await receiver._process_capnp_message(msg.to_bytes())
        assert received == []

    @pytest.mark.asyncio
    async def test_all_valid_connection_states(self):
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def callback(metrics):
            received.append(metrics)

        receiver.callback = callback

        for state_val in range(5):
            await receiver._process_capnp_message(
                _make_metrics_frame(conn_state=state_val)
            )

        assert len(received) == 5
        assert received[0].conn_state == ConnectionState.CONNECTING
        assert received[1].conn_state == ConnectionState.CONNECTED
        assert received[2].conn_state == ConnectionState.DISCONNECTING
        assert received[3].conn_state == ConnectionState.DISCONNECTED
        assert received[4].conn_state == ConnectionState.ERROR


class TestGoInterface:
    def test_init(self):
        gi = GoInterface("/tmp/test_socket")
        assert gi.control_sender is not None

    def test_close_without_connect(self):
        gi = GoInterface("/tmp/test_socket")
        gi.close()  # Should not raise


class TestControlSenderCapnProto:
    def test_auth_token_in_message(self):
        sender = ControlSender("/tmp/test_socket", auth_token="secret")
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        asyncio.get_event_loop().run_until_complete(sender.initiate_discovery(3))

        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.authToken == "secret"
            assert ctrl.which() == "initiateDiscovery"
            assert ctrl.initiateDiscovery.count == 3

    def test_no_auth_token_empty_field(self):
        sender = ControlSender("/tmp/test_socket", auth_token="")
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        asyncio.get_event_loop().run_until_complete(sender.initiate_discovery(5))

        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.authToken == ""
            assert ctrl.initiateDiscovery.count == 5


class TestFeatureExtractor:
    """Test feature extraction from metrics"""

    def test_extract_features(self):
        from ml.feature_extractor import FeatureExtractor

        extractor = FeatureExtractor()

        metrics_history = [
            Metrics(
                timestamp=1000.0 + i,
                peer_id="peer1",
                latency_ms=50.0 + i * 0.1,
                throughput_bps=1000000.0,
                packet_loss_pct=0.01,
                error_count=i % 3,
                bytes_sent=1024 * i,
                bytes_recv=2048 * i,
                stream_count=3,
                conn_state=ConnectionState.CONNECTED
            )
            for i in range(50)
        ]

        features = extractor.extract(metrics_history)
        assert len(features) == extractor.feature_dim

    def test_extract_empty_history(self):
        from ml.feature_extractor import FeatureExtractor

        extractor = FeatureExtractor()
        features = extractor.extract([])
        assert len(features) == extractor.feature_dim
        assert all(f == 0.0 for f in features)


class TestEndToEndPipeline:
    """End-to-end pipeline tests"""

    def test_full_pipeline(self):
        from ml.feature_extractor import FeatureExtractor

        metrics = Metrics(
            timestamp=time.time(),
            peer_id="peer1",
            latency_ms=50.0,
            throughput_bps=1000000.0,
            packet_loss_pct=0.01,
            error_count=0,
            bytes_sent=1024,
            bytes_recv=2048,
            stream_count=3,
            conn_state=ConnectionState.CONNECTED
        )

        extractor = FeatureExtractor()
        features = extractor.extract([metrics])

        assert metrics.peer_id == "peer1"
        assert features.shape[0] == extractor.feature_dim


if __name__ == "__main__":
    pytest.main([__file__, "-v"])

