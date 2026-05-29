"""
Emotion Analysis using BitNet
Real-time emotion detection from speech
"""

import torch
import torch.nn as nn
import numpy as np
from typing import List, Dict, Optional
import logging

logger = logging.getLogger(__name__)


class EmotionAnalyzer:
    """
    Real-time emotion analysis using BitNet
    Detects emotions from speech for soundscape generation
    """
    
    # Emotion categories
    EMOTIONS = [
        "neutral",
        "happy",
        "sad",
        "angry",
        "fearful",
        "surprised",
        "disgusted",
        "excited",
        "calm",
        "anxious"
    ]
    
    def __init__(self, model_path: str = "models/bitnet_emotion.pth"):
        self.model_path = model_path
        self.model = None
        self.device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
        logger.info(f"Emotion Analyzer initialized on {self.device}")
    
    def load_model(self) -> bool:
        """Load BitNet emotion model"""
        try:
            if self.model is None:
                self.model = BitNetEmotionModel(
                    n_emotions=len(self.EMOTIONS),
                    d_model=256,
                    n_heads=4,
                    n_layers=4
                )
                
                try:
                    state_dict = torch.load(self.model_path, map_location=self.device)
                    self.model.load_state_dict(state_dict)
                    logger.info(f"Loaded emotion model from {self.model_path}")
                except FileNotFoundError:
                    logger.warning(f"Model file not found: {self.model_path}")
                    logger.info("Using randomly initialized model (for demo)")
                
                self.model.to(self.device)
                self.model.eval()
            
            return True
        except Exception as e:
            logger.error(f"Failed to load emotion model: {e}")
            return False
    
    def analyze(self, audio: np.ndarray) -> Optional[Dict[str, float]]:
        """
        Analyze emotion from audio
        
        Args:
            audio: Input audio as numpy array
        
        Returns:
            Dictionary mapping emotion names to probabilities
        """
        if not self.load_model():
            return None
        
        try:
            # Extract features
            features = self._extract_features(audio)
            features_tensor = torch.from_numpy(features).float().unsqueeze(0).to(self.device)
            
            # Predict emotions
            with torch.no_grad():
                emotion_probs = self.model(features_tensor)
                emotion_probs = torch.softmax(emotion_probs, dim=-1)
            
            # Convert to dictionary
            emotion_dict = {
                emotion: float(prob)
                for emotion, prob in zip(self.EMOTIONS, emotion_probs[0].cpu().numpy())
            }
            
            logger.info(f"Detected emotions: {emotion_dict}")
            return emotion_dict
            
        except Exception as e:
            logger.error(f"Emotion analysis failed: {e}")
            return None
    
    def get_emotion_vector(self, audio: np.ndarray) -> Optional[List[float]]:
        """
        Get emotion vector for soundscape generation
        
        Returns:
            List of emotion probabilities
        """
        emotion_dict = self.analyze(audio)
        if emotion_dict:
            return [emotion_dict[emotion] for emotion in self.EMOTIONS]
        return None
    
    def get_dominant_emotion(self, audio: np.ndarray) -> Optional[str]:
        """Get the dominant emotion"""
        emotion_dict = self.analyze(audio)
        if emotion_dict:
            return max(emotion_dict.items(), key=lambda x: x[1])[0]
        return None
    
    def _extract_features(self, audio: np.ndarray) -> np.ndarray:
        """Extract features from audio for emotion analysis"""
        # Normalize audio
        audio = audio / (np.max(np.abs(audio)) + 1e-8)
        
        # Create feature vector
        features = np.zeros((50, 40))  # 50 frames, 40 features
        
        # Fill with audio statistics
        for i in range(min(50, len(audio) // 320)):
            frame = audio[i*320:(i+1)*320]
            # Simple features: mean, std, energy, zero-crossing rate
            features[i, 0] = np.mean(frame)
            features[i, 1] = np.std(frame)
            features[i, 2] = np.sum(frame ** 2)
            features[i, 3] = np.sum(np.abs(np.diff(np.sign(frame)))) / len(frame)
            # Fill rest with frame data
            features[i, 4:min(40, 4+len(frame))] = frame[:36]
        
        return features


class BitNetEmotionModel(nn.Module):
    """BitNet-based emotion classification model"""
    
    def __init__(self, n_emotions: int, d_model: int, n_heads: int, n_layers: int):
        super().__init__()
        self.d_model = d_model
        
        # Feature projection
        self.feature_proj = nn.Linear(40, d_model)
        
        # Transformer encoder
        self.encoder = nn.TransformerEncoder(
            nn.TransformerEncoderLayer(d_model, n_heads, dim_feedforward=d_model*4),
            num_layers=n_layers
        )
        
        # Classification head
        self.classifier = nn.Sequential(
            nn.Linear(d_model, d_model // 2),
            nn.ReLU(),
            nn.Dropout(0.1),
            nn.Linear(d_model // 2, n_emotions)
        )
    
    def forward(self, features: torch.Tensor) -> torch.Tensor:
        """
        Forward pass
        
        Args:
            features: (batch, seq_len, feat_dim)
        
        Returns:
            emotion_logits: (batch, n_emotions)
        """
        # Project features
        x = self.feature_proj(features)  # (batch, seq, d_model)
        
        # Encode
        x = x.transpose(0, 1)  # (seq, batch, d_model)
        x = self.encoder(x)
        
        # Pool over sequence
        x = x.mean(dim=0)  # (batch, d_model)
        
        # Classify
        logits = self.classifier(x)  # (batch, n_emotions)
        
        return logits
