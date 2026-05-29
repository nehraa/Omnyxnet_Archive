"""
BitNet-based predictor for node health and resource availability.
Uses custom 1-bit model with ternary quantization.
"""

import torch
import numpy as np
from typing import List, Dict
from dataclasses import dataclass
import time

from .bitnet.model import BitNetModel, create_model
from .feature_extractor import FeatureExtractor, Metrics

# Confidence score used for batch predictions where per-sample confidence is
# not individually computed.  Reflects the average reliability expected from
# the model across a population of peers.
_BATCH_CONFIDENCE_DEFAULT = 0.8


@dataclass
class NodeHealthPrediction:
    """Predicted health status of a remote peer.

    Produced by :class:`BitNetPredictor` after running inference on the peer's
    recent network metrics.  All probability values are in [0.0, 1.0].
    """
    peer_id: str                       # Identifier of the predicted peer
    availability_probability: float    # Likelihood the peer stays available (1.0 = fully healthy)
    predicted_uptime_minutes: float    # How long the peer is expected to remain connected
    confidence: float                  # Model confidence in this prediction (higher = more reliable)
    timestamp: float                   # Unix timestamp when the prediction was generated


@dataclass
class ResourceAvailability:
    """Predicted resource capacity of a remote peer.

    All fields represent *available* (free/spare) resources, not total capacity.
    Produced by :class:`BitNetPredictor.predict_resources` /
    :class:`BitNetPredictor.predict_resources_batch`.
    """
    peer_id: str                        # Identifier of the predicted peer
    cpu_available_pct: float            # Estimated spare CPU (0–100 %)
    memory_available_mb: float          # Estimated free memory in megabytes
    bandwidth_available_mbps: float     # Estimated spare bandwidth in Mbps
    confidence: float                   # Model confidence in this prediction (higher = more reliable)


class BitNetPredictor:
    """BitNet-based node health and resource predictor.

    Uses a ternary-quantised (1.58-bit) neural network to predict:
    - Node health: availability probability and expected remaining uptime.
    - Resource availability: spare CPU, memory, and bandwidth.

    Inference is performed on a ``torch.device`` selected at construction time
    (GPU when available, CPU otherwise).  Call :meth:`predict_health` for a
    single peer or :meth:`predict_batch` / :meth:`predict_resources_batch` for
    efficient multi-peer inference.
    """
    
    def __init__(self, model_path: str = None):
        """Initialise the predictor and optionally load a pre-trained model.

        Args:
            model_path: Path to a ``torch.save`` checkpoint file containing a
                ``{'model_state_dict': ..., 'feature_dim': ...}`` dict.
                When *None* the model uses random weights (useful for testing).
        """
        # Prefer GPU for faster batch inference; fall back to CPU automatically.
        self.device = torch.device('cuda' if torch.cuda.is_available() else 'cpu')
        self.feature_extractor = FeatureExtractor()
        
        # Instantiate model with the same input dimensionality used during training.
        self.model = create_model(input_dim=self.feature_extractor.feature_dim)
        self.model.to(self.device)
        
        # Load pre-trained checkpoint so inference starts from meaningful weights.
        if model_path:
            self._load_model(model_path)
        
        # Apply ternary weight quantisation before entering inference mode so
        # subsequent forward passes use the efficient 1.58-bit representation.
        self.model.quantize_for_inference()
        self.model.eval()
        
        print(f"BitNetPredictor initialized on {self.device}")
        print(f"Model size: {self.model.get_model_size_mb():.2f} MB")
    
    def predict_health(self, metrics_history: List[Metrics]) -> NodeHealthPrediction:
        """
        Predict node health based on metrics history.
        
        Args:
            metrics_history: Recent metrics for the node (last 5 minutes recommended)
            
        Returns:
            NodeHealthPrediction with availability probability and uptime
        """
        if not metrics_history:
            # No data available, return neutral prediction
            return NodeHealthPrediction(
                peer_id="unknown",
                availability_probability=0.5,
                predicted_uptime_minutes=60.0,
                confidence=0.0,
                timestamp=time.time()
            )
        
        # Extract features
        features = self.feature_extractor.extract(metrics_history)
        features_tensor = torch.tensor(features, dtype=torch.float32).unsqueeze(0).to(self.device)
        
        # Run inference
        with torch.no_grad():
            output = self.model(features_tensor)
        
        # Extract predictions
        availability = float(output['availability_probability'][0].cpu().numpy())
        uptime = float(output['predicted_uptime_minutes'][0].cpu().numpy())
        
        # Calculate confidence based on data quality
        confidence = self._calculate_confidence(metrics_history, features)
        
        return NodeHealthPrediction(
            peer_id=metrics_history[-1].peer_id,
            availability_probability=availability,
            predicted_uptime_minutes=uptime,
            confidence=confidence,
            timestamp=time.time()
        )
    
    def predict_resources(self, metrics_history: List[Metrics]) -> ResourceAvailability:
        """
        Predict resource availability based on metrics history.
        
        Args:
            metrics_history: Recent metrics for the node
            
        Returns:
            ResourceAvailability with CPU, memory, and bandwidth predictions
        """
        if not metrics_history:
            return ResourceAvailability(
                peer_id="unknown",
                cpu_available_pct=50.0,
                memory_available_mb=1024.0,
                bandwidth_available_mbps=100.0,
                confidence=0.0
            )
        
        # Extract features
        features = self.feature_extractor.extract(metrics_history)
        features_tensor = torch.tensor(features, dtype=torch.float32).unsqueeze(0).to(self.device)
        
        # Run inference
        with torch.no_grad():
            output = self.model(features_tensor)
        
        # Extract resource predictions
        cpu_avail = float(output['cpu_available_pct'][0].cpu().numpy())
        mem_avail = float(output['memory_available_mb'][0].cpu().numpy())
        bw_avail = float(output['bandwidth_available_mbps'][0].cpu().numpy())
        
        # Calculate confidence
        confidence = self._calculate_confidence(metrics_history, features)
        
        return ResourceAvailability(
            peer_id=metrics_history[-1].peer_id,
            cpu_available_pct=cpu_avail,
            memory_available_mb=mem_avail,
            bandwidth_available_mbps=bw_avail,
            confidence=confidence
        )
    
    def predict_resources_batch(self, metrics_histories: Dict[str, List[Metrics]]) -> Dict[str, 'ResourceAvailability']:
        """Predict resource availability for multiple peers in a single forward pass.

        Batching all peers together is significantly more efficient than calling
        :meth:`predict_resources` individually, particularly on GPU, because it
        avoids per-call CUDA kernel launch overhead.

        Peers with empty metrics histories are silently skipped and will not appear
        in the returned dict.

        Args:
            metrics_histories: Mapping of ``peer_id`` → list of recent
                :class:`~ml.feature_extractor.Metrics` objects.  The list
                should cover at least the last 5 minutes of observations for
                best prediction quality.

        Returns:
            Mapping of ``peer_id`` → :class:`ResourceAvailability`.  Only peers
            with non-empty histories are included.  Results are **not** sorted;
            use :meth:`~PeerPoolManager.get_peers_with_resources` for a filtered
            and sorted view.
        """
        if not metrics_histories:
            return {}

        # Collect feature vectors and keep a parallel list of peer IDs so we
        # can reconstruct the peer→result mapping after batch inference.
        features_list = []
        peer_ids = []

        for peer_id, metrics_history in metrics_histories.items():
            if metrics_history:
                # Convert raw metric objects to a fixed-length numeric feature vector.
                features = self.feature_extractor.extract(metrics_history)
                features_list.append(features)
                peer_ids.append(peer_id)

        if not features_list:
            # All histories were empty; nothing to infer.
            return {}

        # Stack individual feature vectors into a 2-D batch tensor of shape
        # (num_peers, feature_dim) and move it to the inference device.
        features_batch = torch.tensor(np.array(features_list), dtype=torch.float32).to(self.device)

        # Run a single forward pass for all peers simultaneously.
        # torch.no_grad() disables gradient tracking for pure inference speed.
        with torch.no_grad():
            output = self.model(features_batch)

        # Unpack the batch output back into per-peer ResourceAvailability objects.
        results = {}
        for i, peer_id in enumerate(peer_ids):
            # Move scalar predictions back to CPU and convert to plain Python floats.
            cpu_avail = float(output['cpu_available_pct'][i].cpu().numpy())
            mem_avail = float(output['memory_available_mb'][i].cpu().numpy())
            bw_avail = float(output['bandwidth_available_mbps'][i].cpu().numpy())

            results[peer_id] = ResourceAvailability(
                peer_id=peer_id,
                cpu_available_pct=cpu_avail,
                memory_available_mb=mem_avail,
                bandwidth_available_mbps=bw_avail,
                # Batch mode uses a fixed confidence; per-sample confidence would
                # require running _calculate_confidence for each peer individually.
                confidence=_BATCH_CONFIDENCE_DEFAULT,
            )

        return results

    def predict_batch(self, metrics_histories: Dict[str, List[Metrics]]) -> Dict[str, NodeHealthPrediction]:
        """
        Predict health for multiple peers in a batch (more efficient).
        
        Args:
            metrics_histories: Dictionary mapping peer_id to metrics history
            
        Returns:
            Dictionary mapping peer_id to NodeHealthPrediction
        """
        if not metrics_histories:
            return {}
        
        # Extract features for all peers
        features_list = []
        peer_ids = []
        
        for peer_id, metrics_history in metrics_histories.items():
            if metrics_history:
                features = self.feature_extractor.extract(metrics_history)
                features_list.append(features)
                peer_ids.append(peer_id)
        
        if not features_list:
            return {}
        
        # Create batch tensor
        features_batch = torch.tensor(np.array(features_list), dtype=torch.float32).to(self.device)
        
        # Run batch inference
        with torch.no_grad():
            output = self.model(features_batch)
        
        # Create predictions for each peer
        predictions = {}
        for i, peer_id in enumerate(peer_ids):
            availability = float(output['availability_probability'][i].cpu().numpy())
            uptime = float(output['predicted_uptime_minutes'][i].cpu().numpy())
            
            predictions[peer_id] = NodeHealthPrediction(
                peer_id=peer_id,
                availability_probability=availability,
                predicted_uptime_minutes=uptime,
                confidence=_BATCH_CONFIDENCE_DEFAULT,
                timestamp=time.time()
            )
        
        return predictions
    
    def _calculate_confidence(self, metrics_history: List[Metrics], features: np.ndarray) -> float:
        """
        Calculate prediction confidence based on data quality.
        More data and stable connections = higher confidence.
        """
        if not metrics_history:
            return 0.0
        
        # Factors affecting confidence:
        # 1. Amount of data (more is better)
        data_score = min(len(metrics_history) / 100.0, 1.0)
        
        # 2. Connection stability (fewer state changes is better)
        # Feature index 8 = state_changes
        stability_score = 1.0
        if len(features) > 8:
            state_changes = features[8]
            stability_score = max(0.0, 1.0 - state_changes / 10.0)
        
        # 3. Latency stability (lower std is better)
        # Feature index 1 = latency_std
        latency_score = 1.0
        if len(features) > 1:
            latency_std = features[1]
            latency_score = max(0.0, 1.0 - latency_std / 100.0)
        
        # Combine scores
        confidence = (data_score * 0.4 + stability_score * 0.4 + latency_score * 0.2)
        
        return float(np.clip(confidence, 0.0, 1.0))
    
    def _load_model(self, path: str):
        """Load pre-trained model from disk"""
        try:
            checkpoint = torch.load(path, map_location=self.device)
            self.model.load_state_dict(checkpoint['model_state_dict'])
            print(f"Loaded model from {path}")
        except Exception as e:
            print(f"Failed to load model from {path}: {e}")
            print("Using randomly initialized model")
    
    def save_model(self, path: str):
        """Save model to disk"""
        torch.save({
            'model_state_dict': self.model.state_dict(),
            'feature_dim': self.feature_extractor.feature_dim,
        }, path)
        print(f"Saved model to {path}")


if __name__ == "__main__":
    # Test predictor
    from .feature_extractor import ConnectionState
    
    predictor = BitNetPredictor()
    
    # Create sample metrics history
    metrics_history = [
        Metrics(
            timestamp=1000.0 + i,
            peer_id="peer1",
            latency_ms=50.0 + np.random.randn() * 5.0,
            throughput_bps=1000000.0,
            packet_loss_pct=0.01,
            error_count=0,
            bytes_sent=1024 * i,
            bytes_recv=2048 * i,
            stream_count=3,
            conn_state=ConnectionState.CONNECTED
        )
        for i in range(100)
    ]
    
    # Test single prediction
    health_pred = predictor.predict_health(metrics_history)
    print(f"\nHealth Prediction for {health_pred.peer_id}:")
    print(f"  Availability: {health_pred.availability_probability:.2%}")
    print(f"  Predicted Uptime: {health_pred.predicted_uptime_minutes:.1f} minutes")
    print(f"  Confidence: {health_pred.confidence:.2%}")
    
    # Test resource prediction
    resource_pred = predictor.predict_resources(metrics_history)
    print(f"\nResource Prediction for {resource_pred.peer_id}:")
    print(f"  CPU Available: {resource_pred.cpu_available_pct:.1f}%")
    print(f"  Memory Available: {resource_pred.memory_available_mb:.1f} MB")
    print(f"  Bandwidth Available: {resource_pred.bandwidth_available_mbps:.1f} Mbps")
    print(f"  Confidence: {resource_pred.confidence:.2%}")
    
    # Test batch prediction
    metrics_histories = {
        f"peer{i}": [
            Metrics(
                timestamp=1000.0 + j,
                peer_id=f"peer{i}",
                latency_ms=50.0 + np.random.randn() * 5.0,
                throughput_bps=1000000.0,
                packet_loss_pct=0.01,
                error_count=0,
                bytes_sent=1024 * j,
                bytes_recv=2048 * j,
                stream_count=3,
                conn_state=ConnectionState.CONNECTED
            )
			 for j in range(50)
        ]
        for i in range(10)
    }
    
    import time
    start = time.time()
    batch_predictions = predictor.predict_batch(metrics_histories)
    elapsed = time.time() - start
    
    print(f"\nBatch prediction for {len(batch_predictions)} peers took {elapsed*1000:.1f}ms")
    print(f"Average per peer: {elapsed/len(batch_predictions)*1000:.1f}ms")
