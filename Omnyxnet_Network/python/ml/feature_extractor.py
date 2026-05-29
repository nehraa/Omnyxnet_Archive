"""
Feature extraction from network metrics for ML model.
Converts raw metrics into numerical features for prediction.
"""

import numpy as np
from datetime import datetime
from typing import List
from dataclasses import dataclass
from enum import Enum


class ConnectionState(Enum):
    CONNECTING = 0
    CONNECTED = 1
    DISCONNECTING = 2
    DISCONNECTED = 3
    ERROR = 4

    @classmethod
    def from_int(cls, value: int) -> 'ConnectionState':
        """Safely convert integer to ConnectionState, defaulting to CONNECTED for unknown values"""
        try:
            return cls(value)
        except ValueError:
            # Default to CONNECTED for unknown states to prevent crashes
            return cls.CONNECTED


@dataclass
class Metrics:
    """Metrics received from a Receptor"""
    timestamp: float
    peer_id: str
    latency_ms: float
    throughput_bps: float
    packet_loss_pct: float
    error_count: int
    bytes_sent: int
    bytes_recv: int
    stream_count: int
    conn_state: ConnectionState


class FeatureExtractor:
    """Extract features from metrics history for ML model"""
    
    def __init__(self):
        self.feature_dim = 15  # Total number of features
    
    def extract(self, metrics_history: List[Metrics]) -> np.ndarray:
        """
        Extract numerical features from metrics history.
        
        Features include:
        - Latency statistics (mean, std, trend)
        - Throughput statistics (mean, std)
        - Packet loss rate
        - Error rate and trend
        - Connection stability
        - Time-of-day encoding
        
        Returns:
            numpy array of shape (feature_dim,)
        """
        if not metrics_history:
            return np.zeros(self.feature_dim)
        
        features = []
        
        # Latency features (3)
        latencies = [m.latency_ms for m in metrics_history]
        features.append(np.mean(latencies))  # Mean latency
        features.append(np.std(latencies))   # Latency variance
        features.append(self._calculate_trend(latencies))  # Latency trend
        
        # Throughput features (2)
        throughputs = [m.throughput_bps for m in metrics_history]
        features.append(np.mean(throughputs))  # Mean throughput
        features.append(np.std(throughputs))   # Throughput variance
        
        # Packet loss (1)
        packet_losses = [m.packet_loss_pct for m in metrics_history]
        features.append(np.mean(packet_losses))  # Mean packet loss
        
        # Error features (2)
        error_counts = [m.error_count for m in metrics_history]
        features.append(sum(error_counts))  # Total errors
        features.append(self._calculate_trend(error_counts))  # Error trend
        
        # Connection stability (1)
        state_changes = self._count_state_changes(metrics_history)
        features.append(float(state_changes))
        
        # Stream count (1)
        stream_counts = [m.stream_count for m in metrics_history]
        features.append(np.mean(stream_counts))  # Average stream count
        
        # Bytes transferred features (2)
        bytes_sent = [m.bytes_sent for m in metrics_history]
        bytes_recv = [m.bytes_recv for m in metrics_history]
        features.append(np.mean(bytes_sent))
        features.append(np.mean(bytes_recv))
        
        # Time-of-day features (2) - cyclical encoding based on metric timestamp
        last_timestamp = metrics_history[-1].timestamp
        hour = datetime.fromtimestamp(last_timestamp).hour
        features.append(np.sin(2 * np.pi * hour / 24))  # Sin component
        features.append(np.cos(2 * np.pi * hour / 24))  # Cos component
        
        # Connection duration (1)
        if metrics_history:
            duration_seconds = metrics_history[-1].timestamp - metrics_history[0].timestamp
            features.append(duration_seconds)
        else:
            features.append(0.0)
        
        return np.array(features, dtype=np.float32)
    
    def _calculate_trend(self, values: List[float]) -> float:
        """
        Calculate trend (slope) using simple linear regression.
        Positive = increasing, Negative = decreasing
        """
        if len(values) < 2:
            return 0.0
        
        x = np.arange(len(values))
        y = np.array(values)
        
        # Simple linear regression: y = mx + b
        n = len(x)
        slope = (n * np.sum(x * y) - np.sum(x) * np.sum(y)) / (n * np.sum(x**2) - np.sum(x)**2 + 1e-10)
        
        return float(slope)
    
    def _count_state_changes(self, metrics_history: List[Metrics]) -> int:
        """Count connection state changes (indicator of instability)"""
        changes = 0
        for i in range(1, len(metrics_history)):
            if metrics_history[i].conn_state != metrics_history[i-1].conn_state:
                changes += 1
        return changes
    
    def get_feature_names(self) -> List[str]:
        """Get names of all features for interpretability"""
        return [
            'latency_mean',
            'latency_std',
            'latency_trend',
            'throughput_mean',
            'throughput_std',
            'packet_loss_mean',
            'error_count_total',
            'error_trend',
            'state_changes',
            'stream_count_mean',
            'bytes_sent_mean',
            'bytes_recv_mean',
            'hour_sin',
            'hour_cos',
            'connection_duration',
        ]


if __name__ == "__main__":
    # Test feature extraction
    extractor = FeatureExtractor()
    
    # Create sample metrics
    metrics_history = [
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
    
    features = extractor.extract(metrics_history)
    feature_names = extractor.get_feature_names()
    
    print(f"Extracted {len(features)} features:")
    for name, value in zip(feature_names, features):
        print(f"  {name}: {value:.4f}")
