"""
Main entry point for Python ML layer.
Coordinates all ML components and processes metrics from Go layer.
Includes AI features: Translation, Emotion Analysis, Digital Twin
"""

import asyncio
import logging
import numpy as np
from dataclasses import dataclass
from typing import Optional, Dict, Any

from ml.metrics_history import MetricsHistory
from ml.bitnet_predictor import BitNetPredictor
from ml.peer_pool_manager import PeerPoolManager
from ml.continuous_learner import ContinuousLearner
from ml.translation import BitNetTranslation
from ml.emotion import EmotionAnalyzer
from ml.digital_twin import DigitalTwin
from ml.dream_map import DreamMapGenerator
from capnproto.comm import MetricsReceiver, GoInterface
from ipc.client import IPCClient

# Record a healthy training sample every this many metrics observations per
# peer.  60 observations at 1/s is roughly once per minute, balancing training
# data volume against overhead.
_HEALTHY_SAMPLE_INTERVAL = 60


@dataclass
class MLConfig:
    """Configuration for ML layer"""
    target_peer_count: int = 20
    model_path: str = None
    prediction_interval_sec: float = 60.0
    health_threshold: float = 0.5
    max_history_minutes: int = 60
    # Socket where Go sends metrics (Python listens)
    metrics_addr: str = "/tmp/omnyxnet_ml.sock"
    # Socket where Go listens for control (Python connects)
    control_addr: str = "/tmp/omnyxnet_go.sock"
    # Rust backend IPC
    rust_backend_addr: str = "127.0.0.1:9000"
    # AI features
    enable_translation: bool = True
    enable_emotion: bool = True
    enable_digital_twin: bool = True
    user_id: str = "default_user"


class MLLayer:
    """Main ML layer: coordinates metrics ingestion, health prediction, and peer lifecycle.

    Component relationships:
    - :class:`MetricsReceiver` listens on a Unix socket for CSV metric lines
      streamed by the Go layer's Receptor objects.
    - Each received :class:`~ml.feature_extractor.Metrics` object is stored in
      :class:`MetricsHistory` and forwarded to :class:`PeerPoolManager`.
    - :class:`PeerPoolManager` runs a background loop that calls
      :class:`BitNetPredictor` to evaluate peer health and resource availability,
      and issues discovery/disconnect commands back to the Go layer via
      :class:`GoInterface`.
    - :class:`ContinuousLearner` runs a separate daemon thread that periodically
      fine-tunes the :class:`BitNetPredictor` using labeled samples collected
      from real peer behavior.
    """
    
    def __init__(self, config: MLConfig):
        self.config = config
        self.logger = logging.getLogger(__name__)
        
        # Core prediction pipeline: history → features → predictions.
        self.metrics_history = MetricsHistory(max_history_minutes=config.max_history_minutes)
        self.predictor = BitNetPredictor(model_path=config.model_path)
        self.peer_pool = PeerPoolManager(target_count=config.target_peer_count)
        
        # IPC: Go→Python metrics socket and Python→Go control socket.
        self.metrics_receiver = MetricsReceiver(config.metrics_addr)
        self.go_interface = GoInterface(config.control_addr)

        # Background fine-tuning of the predictor using observed peer behavior.
        # Configured to retrain every 30 minutes when ≥50 samples have been collected.
        self.continuous_learner = ContinuousLearner(
            self.predictor,
            retrain_interval_sec=1800.0,
            min_samples=50,
            model_save_path=config.model_path,
        )
        
        # Rust backend IPC client
        self.rust_client: Optional[IPCClient] = None
        
        # AI features
        self.translator: Optional[BitNetTranslation] = None
        self.emotion_analyzer: Optional[EmotionAnalyzer] = None
        self.digital_twin: Optional[DigitalTwin] = None
        self.dream_map: Optional[DreamMapGenerator] = None
        
        # Initialize AI features if enabled
        if config.enable_translation:
            self.translator = BitNetTranslation(model_path="models/bitnet_translation.pth")
            self.logger.info("Translation feature enabled")
        
        if config.enable_emotion:
            self.emotion_analyzer = EmotionAnalyzer(model_path="models/bitnet_emotion.pth")
            self.logger.info("Emotion analysis feature enabled")
        
        if config.enable_digital_twin:
            self.digital_twin = DigitalTwin(
                user_id=config.user_id,
                model_path="models/digital_twin"
            )
            self.logger.info("Digital Twin feature enabled")
        
        # Initialize Dream Map (always enabled)
        self.dream_map = DreamMapGenerator(size=20, resolution=32)
        self.logger.info("Dream Map feature enabled")
        
        # Set dependencies
        self.peer_pool.set_dependencies(
            metrics_history=self.metrics_history,
            predictor=self.predictor,
            go_interface=self.go_interface
        )
        
        self.logger.info("ML Layer initialized with AI features")
    
    async def start(self):
        """Start the ML layer"""
        self.logger.info("Starting ML layer...")
        
        # Connect to Rust backend
        await self._connect_to_rust_backend()
        
        # Start receiving metrics
        await self.metrics_receiver.start(self.process_metrics)
        
        # Start peer pool manager
        await self.peer_pool.start()
        
        # Start continuous learning
        self.continuous_learner.start()
        
        # Connect to Go layer control socket (retry in background)
        asyncio.create_task(self._connect_to_go_layer())
        
        self.logger.info("ML layer started successfully")
    
    async def _connect_to_rust_backend(self):
        """Connect to Rust backend for encryption and file operations"""
        try:
            self.rust_client = IPCClient(self.config.rust_backend_addr)
            if self.rust_client.connect():
                self.logger.info("Connected to Rust backend")
                
                # Set encryption mode
                self.rust_client.set_encryption_mode("warrior")
            else:
                self.logger.warning("Failed to connect to Rust backend")
                self.rust_client = None
        except Exception as e:
            self.logger.error(f"Error connecting to Rust backend: {e}")
            self.rust_client = None
    
    async def _connect_to_go_layer(self):
        """Connect to Go layer context"""
        try:
            await self.go_interface.connect()
            self.logger.info("Connected to Go layer control interface")
        except Exception as e:
            self.logger.warning(f"Failed to connect to Go layer (might verify later): {e}")

    async def stop(self):
        """Stop the ML layer gracefully"""
        self.logger.info("Stopping ML layer...")
        
        await self.peer_pool.stop()
        await self.metrics_receiver.stop()
        self.go_interface.close()
        self.continuous_learner.stop()
        
        if self.rust_client:
            self.rust_client.close()
        
        self.logger.info("ML layer stopped")
    
    async def process_metrics(self, metrics):
        """Ingest a single metrics sample from the Go layer.

        Called by :class:`MetricsReceiver` every time a complete CSV line is
        received over the Unix socket.  Performs three side-effects:

        1. Appends the sample to ``metrics_history`` so the prediction pipeline
           has up-to-date data.
        2. Registers the peer with ``peer_pool`` on first observation.
        3. Every :data:`_HEALTHY_SAMPLE_INTERVAL` observations feeds the recent
           history to :attr:`continuous_learner` as a positive (healthy) training
           example, since the peer is still connected and sending metrics.

        Args:
            metrics: A :class:`~ml.feature_extractor.Metrics` dataclass instance.
        """
        # Store the observation in the sliding-window history for this peer.
        self.metrics_history.add_metrics(metrics)
        
        # Auto-register peers on first metric observation so the pool manager
        # can include them in health checks immediately.
        if metrics.peer_id not in self.peer_pool.active_peers:
            self.peer_pool.add_peer(metrics.peer_id)

        # Periodically record a healthy training sample.  A peer that is still
        # sending metrics is, by definition, alive – so its recent feature vector
        # is a positive example for the continuous learner.
        history = self.metrics_history.get_history(metrics.peer_id, minutes=5)
        if len(history) % _HEALTHY_SAMPLE_INTERVAL == 0 and len(history) > 0:
            self.continuous_learner.record_peer_healthy(
                metrics.peer_id,
                history,
                self.predictor.feature_extractor,
            )

    def get_peers_with_resources(
        self,
        min_cpu_pct: float = 0.0,
        min_memory_mb: float = 0.0,
        min_bandwidth_mbps: float = 0.0,
    ):
        """Return peers predicted to have sufficient available resources.

        This is the public API entry point for resource-aware work routing.
        Delegates to :meth:`PeerPoolManager.get_peers_with_resources`.

        Args:
            min_cpu_pct: Minimum required spare CPU percentage (0–100).
            min_memory_mb: Minimum required free memory in MB.
            min_bandwidth_mbps: Minimum required spare bandwidth in Mbps.

        Returns:
            List of :class:`~ml.bitnet_predictor.ResourceAvailability` objects
            for qualifying peers, sorted by descending CPU availability.
        """
        return self.peer_pool.get_peers_with_resources(
            min_cpu_pct=min_cpu_pct,
            min_memory_mb=min_memory_mb,
            min_bandwidth_mbps=min_bandwidth_mbps,
        )
    
    # AI Feature Methods
    
    async def translate_audio(
        self,
        audio: np.ndarray,
        source_lang: str,
        target_lang: str,
        preserve_voice: bool = True
    ) -> Optional[Dict[str, Any]]:
        """
        Translate audio from source to target language
        
        Args:
            audio: Audio data as numpy array
            source_lang: Source language code (e.g., 'en', 'es')
            target_lang: Target language code
            preserve_voice: Whether to preserve voice characteristics
        
        Returns:
            Dictionary with 'audio' and 'text' keys, or None on failure
        """
        if not self.translator:
            self.logger.error("Translation feature not enabled")
            return None
        
        try:
            # Encrypt audio before processing if Rust backend available
            if self.rust_client:
                audio_bytes = audio.tobytes()
                encrypted = self.rust_client.encrypt_data(audio_bytes, "warrior")
                if encrypted:
                    # Decrypt for processing (in production, process encrypted)
                    decrypted = self.rust_client.decrypt_data(encrypted, "warrior")
                    if decrypted:
                        audio = np.frombuffer(decrypted, dtype=audio.dtype)
            
            # Translate
            translated_audio, translated_text = self.translator.translate(
                audio, source_lang, target_lang, preserve_voice
            )
            
            if translated_audio is not None:
                return {
                    "audio": translated_audio,
                    "text": translated_text,
                    "source_lang": source_lang,
                    "target_lang": target_lang
                }
            return None
        except Exception as e:
            self.logger.error(f"Translation failed: {e}")
            return None
    
    async def analyze_emotion(self, audio: np.ndarray) -> Optional[Dict[str, float]]:
        """
        Analyze emotion from audio
        
        Args:
            audio: Audio data as numpy array
        
        Returns:
            Dictionary mapping emotion names to probabilities
        """
        if not self.emotion_analyzer:
            self.logger.error("Emotion analysis feature not enabled")
            return None
        
        try:
            emotions = self.emotion_analyzer.analyze(audio)
            return emotions
        except Exception as e:
            self.logger.error(f"Emotion analysis failed: {e}")
            return None
    
    async def train_digital_twin(
        self,
        conversation_data: list,
        epochs: int = 10
    ) -> float:
        """
        Train Digital Twin on user's conversation data
        
        Args:
            conversation_data: List of {"message": str, "response": str} pairs
            epochs: Number of training epochs
        
        Returns:
            Training progress (0.0 to 1.0)
        """
        if not self.digital_twin:
            self.logger.error("Digital Twin feature not enabled")
            return 0.0
        
        try:
            progress = self.digital_twin.train(conversation_data, epochs)
            self.logger.info(f"Digital Twin training complete: {progress*100:.1f}%")
            return progress
        except Exception as e:
            self.logger.error(f"Digital Twin training failed: {e}")
            return 0.0
    
    async def digital_twin_respond(self, message: str) -> Optional[str]:
        """
        Generate response using Digital Twin
        
        Args:
            message: Input message
        
        Returns:
            Generated response in user's style
        """
        if not self.digital_twin:
            self.logger.error("Digital Twin feature not enabled")
            return None
        
        try:
            response = self.digital_twin.respond(message)
            return response
        except Exception as e:
            self.logger.error(f"Digital Twin response failed: {e}")
            return None
    
    async def process_message_for_dream_map(
        self,
        message_content: str,
        sender_id: str
    ) -> Optional[Dict[str, Any]]:
        """
        Process message and update Dream Map
        
        Args:
            message_content: Message text
            sender_id: ID of message sender
        
        Returns:
            Dictionary with terrain data for frontend
        """
        if not self.dream_map:
            self.logger.error("Dream Map not initialized")
            return None
        
        try:
            # Analyze emotion if available
            emotion_vector = None
            if self.emotion_analyzer and message_content:
                # For text messages, we'd need audio, so skip emotion analysis
                # In production, this would analyze voice messages
                pass
            
            # Update Dream Map
            terrain = self.dream_map.update_from_message(message_content, emotion_vector)
            
            # Export for frontend
            terrain_data = self.dream_map.export_for_frontend(terrain)
            
            # Send to frontend via Rust backend
            if self.rust_client:
                await self._send_terrain_to_frontend(terrain_data)
            
            return terrain_data
        except Exception as e:
            self.logger.error(f"Dream Map update failed: {e}")
            return None
    
    async def _send_terrain_to_frontend(self, terrain_data: Dict[str, Any]):
        """Send terrain data to frontend via Rust backend"""
        try:
            if self.rust_client:
                # Send terrain update message
                message = {
                    "type": "TerrainUpdate",
                    "data": terrain_data
                }
                # Use Rust IPC to forward to frontend
                self.rust_client.send_to_frontend(message)
                self.logger.debug("Sent terrain update to frontend")
        except Exception as e:
            self.logger.error(f"Failed to send terrain to frontend: {e}")

async def main():
    """Main entry point for ML layer"""
    # Setup logging
    logging.basicConfig(
        level=logging.INFO,
        format='[%(asctime)s] %(levelname)s %(name)s: %(message)s'
    )
    
    # Create configuration
    config = MLConfig(
        target_peer_count=20,
        model_path="models/bitnet_model.pth",  # Use trained model
        prediction_interval_sec=60.0,
        health_threshold=0.5,
        metrics_addr="/tmp/omnyxnet_ml.sock",
        control_addr="/tmp/omnyxnet_go.sock",
        rust_backend_addr="127.0.0.1:9000",
        enable_translation=True,
        enable_emotion=True,
        enable_digital_twin=True,
        user_id="default_user"
    )
    
    # Create and start ML layer
    ml_layer = MLLayer(config)
    await ml_layer.start()
    
    logging.info("ML Layer is running with AI features:")
    logging.info("  - Real-time Translation (10 languages)")
    logging.info("  - Emotion Analysis (10 emotions)")
    logging.info("  - Digital Twin (personalized AI proxy)")
    logging.info("Press Ctrl+C to stop.")
    
    # Run indefinitely
    try:
        while True:
            await asyncio.sleep(1)
    except KeyboardInterrupt:
        logging.info("Shutdown signal received")
    finally:
        await ml_layer.stop()


if __name__ == "__main__":
    asyncio.run(main())
