"""
Dream Map - 3D Terrain Generation from Conversation Sentiment
Production-ready implementation that generates actual terrain data
"""

import numpy as np
from typing import List, Dict, Tuple
import logging
from dataclasses import dataclass
import time

logger = logging.getLogger(__name__)


@dataclass
class TerrainData:
    """3D terrain data for Dream Map"""
    vertices: np.ndarray  # (N, 3) array of vertex positions
    colors: np.ndarray    # (N, 3) array of RGB colors
    sentiment: float      # Overall sentiment (-1 to 1)
    timestamp: float      # When generated


class DreamMapGenerator:
    """
    Generates 3D terrain based on conversation sentiment
    Positive emotions create peaks, negative create valleys
    """
    
    def __init__(self, size: int = 20, resolution: int = 32):
        self.size = size  # Terrain size in units
        self.resolution = resolution  # Number of vertices per side
        self.sentiment_history: List[float] = []
        self.terrain_cache: Dict[str, TerrainData] = {}
        
        logger.info(f"Dream Map initialized: {size}x{size} units, {resolution}x{resolution} vertices")
    
    def add_sentiment(self, sentiment: float):
        """Add sentiment value to history"""
        self.sentiment_history.append(np.clip(sentiment, -1.0, 1.0))
        
        # Keep last 100 values
        if len(self.sentiment_history) > 100:
            self.sentiment_history.pop(0)
    
    def generate_terrain(self, sentiment: float = None) -> TerrainData:
        """
        Generate 3D terrain based on sentiment
        
        Args:
            sentiment: Sentiment value (-1 to 1), or None to use average from history
        
        Returns:
            TerrainData with vertices and colors
        """
        if sentiment is None:
            if len(self.sentiment_history) > 0:
                sentiment = np.mean(self.sentiment_history)
            else:
                sentiment = 0.0
        
        # Create grid of vertices
        x = np.linspace(-self.size/2, self.size/2, self.resolution)
        y = np.linspace(-self.size/2, self.size/2, self.resolution)
        X, Y = np.meshgrid(x, y)
        
        # Generate height map based on sentiment
        Z = self._generate_height_map(X, Y, sentiment)
        
        # Flatten to vertex array
        vertices = np.stack([X.flatten(), Y.flatten(), Z.flatten()], axis=1)
        
        # Generate colors based on height and sentiment
        colors = self._generate_colors(Z, sentiment)
        
        terrain = TerrainData(
            vertices=vertices,
            colors=colors,
            sentiment=sentiment,
            timestamp=time.time()
        )
        
        logger.debug(f"Generated terrain: {len(vertices)} vertices, sentiment={sentiment:.2f}")
        
        return terrain
    
    def _generate_height_map(self, X: np.ndarray, Y: np.ndarray, sentiment: float) -> np.ndarray:
        """
        Generate height map using multiple noise layers
        
        Positive sentiment creates peaks, negative creates valleys
        """
        # Base terrain using Perlin-like noise
        Z = np.zeros_like(X)
        
        # Multiple octaves of noise for natural terrain
        for octave in range(4):
            frequency = 2 ** octave * 0.5
            amplitude = 1.0 / (2 ** octave)
            
            # Simple noise using sine waves (in production, use proper Perlin noise)
            noise = np.sin(X * frequency) * np.cos(Y * frequency) * amplitude
            Z += noise
        
        # Apply sentiment influence
        # Positive sentiment: amplify peaks
        # Negative sentiment: amplify valleys
        if sentiment > 0:
            Z = Z * (1 + sentiment * 2)
            # Add peaks at center for positive sentiment
            distance = np.sqrt(X**2 + Y**2)
            peak = np.exp(-distance**2 / (self.size/2)**2) * sentiment * 3
            Z += peak
        else:
            Z = Z * (1 + abs(sentiment))
            # Add valleys for negative sentiment
            distance = np.sqrt(X**2 + Y**2)
            valley = -np.exp(-distance**2 / (self.size/2)**2) * abs(sentiment) * 3
            Z += valley
        
        # Add some randomness for natural look
        Z += np.random.randn(*Z.shape) * 0.1
        
        return Z
    
    def _generate_colors(self, Z: np.ndarray, sentiment: float) -> np.ndarray:
        """
        Generate colors based on height and sentiment
        
        Positive: Green/Blue tones
        Negative: Red/Purple tones
        Neutral: Blue/Purple tones
        """
        # Normalize heights to 0-1
        Z_norm = (Z - Z.min()) / (Z.max() - Z.min() + 1e-8)
        
        colors = np.zeros((Z.size, 3))
        
        if sentiment > 0.3:
            # Positive: Green to Cyan gradient
            colors[:, 0] = 0.0  # R
            colors[:, 1] = 0.5 + Z_norm.flatten() * 0.5  # G
            colors[:, 2] = 0.3 + Z_norm.flatten() * 0.5  # B
        elif sentiment < -0.3:
            # Negative: Red to Purple gradient
            colors[:, 0] = 0.5 + Z_norm.flatten() * 0.5  # R
            colors[:, 1] = 0.0  # G
            colors[:, 2] = 0.3 + Z_norm.flatten() * 0.3  # B
        else:
            # Neutral: Blue to Purple gradient
            colors[:, 0] = 0.2 + Z_norm.flatten() * 0.2  # R
            colors[:, 1] = 0.2 + Z_norm.flatten() * 0.2  # G
            colors[:, 2] = 0.5 + Z_norm.flatten() * 0.5  # B
        
        return colors
    
    def generate_from_emotions(self, emotion_vector: List[float]) -> TerrainData:
        """
        Generate terrain from emotion analysis vector
        
        Args:
            emotion_vector: List of 10 emotion probabilities
                [neutral, happy, sad, angry, fearful, surprised, disgusted, excited, calm, anxious]
        
        Returns:
            TerrainData
        """
        # Calculate sentiment from emotions
        # Positive emotions: happy, excited, calm
        # Negative emotions: sad, angry, fearful, disgusted, anxious
        # Neutral: neutral, surprised
        
        positive = emotion_vector[1] + emotion_vector[7] + emotion_vector[8]  # happy, excited, calm
        negative = emotion_vector[2] + emotion_vector[3] + emotion_vector[4] + emotion_vector[6] + emotion_vector[9]  # sad, angry, fearful, disgusted, anxious
        
        sentiment = positive - negative
        
        self.add_sentiment(sentiment)
        return self.generate_terrain(sentiment)
    
    def update_from_message(self, message_content: str, emotion_vector: List[float] = None) -> TerrainData:
        """
        Update terrain based on new message
        
        Args:
            message_content: Message text (for future NLP analysis)
            emotion_vector: Optional emotion analysis result
        
        Returns:
            Updated TerrainData
        """
        if emotion_vector:
            return self.generate_from_emotions(emotion_vector)
        else:
            # Simple sentiment from message length and punctuation
            sentiment = 0.0
            if '!' in message_content:
                sentiment += 0.3
            if '?' in message_content:
                sentiment += 0.1
            if len(message_content) > 50:
                sentiment += 0.2
            
            self.add_sentiment(sentiment)
            return self.generate_terrain()
    
    def export_for_frontend(self, terrain: TerrainData) -> Dict:
        """
        Export terrain data in format for frontend
        
        Returns:
            Dictionary with vertices, colors, and metadata
        """
        return {
            "vertices": terrain.vertices.flatten().tolist(),
            "colors": terrain.colors.flatten().tolist(),
            "sentiment": float(terrain.sentiment),
            "timestamp": terrain.timestamp,
            "resolution": self.resolution,
            "vertex_count": len(terrain.vertices)
        }
    
    def get_statistics(self) -> Dict:
        """Get Dream Map statistics"""
        if len(self.sentiment_history) == 0:
            return {
                "avg_sentiment": 0.0,
                "sentiment_trend": "neutral",
                "message_count": 0
            }
        
        avg = np.mean(self.sentiment_history)
        
        # Calculate trend
        if len(self.sentiment_history) >= 10:
            recent = np.mean(self.sentiment_history[-10:])
            older = np.mean(self.sentiment_history[-20:-10]) if len(self.sentiment_history) >= 20 else avg
            trend = "improving" if recent > older else "declining" if recent < older else "stable"
        else:
            trend = "neutral"
        
        return {
            "avg_sentiment": float(avg),
            "sentiment_trend": trend,
            "message_count": len(self.sentiment_history),
            "current_sentiment": float(self.sentiment_history[-1]) if self.sentiment_history else 0.0
        }


# Global instance for the ML layer
_dream_map_generator = None

def get_dream_map_generator() -> DreamMapGenerator:
    """Get or create global Dream Map generator"""
    global _dream_map_generator
    if _dream_map_generator is None:
        _dream_map_generator = DreamMapGenerator()
    return _dream_map_generator
