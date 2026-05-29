"""
services/emotion.py — Emotion Analysis Service
===============================================

Implements Requirement 5 (Generative Vibe Soundscapes) and Requirement 10
(Dynamic Dream Map Visualization) emotion analysis backbone.

Key features:
  - Real-time speech emotion detection
  - Emotion vector output: [valence, arousal, dominance, intensity, ...]
  - Conversation sentiment tracking for Dream Map terrain updates
  - All processing on-device via BitNet model
"""

import logging
import time
from dataclasses import dataclass
from typing import List, Optional

import numpy as np
import torch

from bitnet.model import BitNetTransformer

logger = logging.getLogger(__name__)

# Emotion dimension names for the output vector.
EMOTION_DIMS = [
    "valence",      # -1 (negative) to +1 (positive)
    "arousal",      # 0 (calm) to 1 (excited)
    "dominance",    # 0 (submissive) to 1 (dominant)
    "intensity",    # 0 (flat) to 1 (strong)
    "joy",
    "sadness",
    "anger",
    "fear",
    "surprise",
    "disgust",
    "anticipation",
    "trust",
]

N_EMOTION_DIMS = len(EMOTION_DIMS)


@dataclass
class EmotionVector:
    """Normalised emotion analysis output."""
    values: List[float]      # Length == N_EMOTION_DIMS
    dominant_emotion: str
    confidence: float
    timestamp: float          # Unix timestamp

    @property
    def valence(self) -> float:
        return self.values[0]

    @property
    def arousal(self) -> float:
        return self.values[1]

    @property
    def sentiment_score(self) -> float:
        """Scalar sentiment score in [-1, +1] (alias for valence)."""
        return self.valence


@dataclass
class ConversationSentiment:
    """Aggregated sentiment for an entire conversation dimension."""
    dimension_id: str
    rolling_sentiment: float     # Exponential moving average of valence
    heat_level: float            # Conversation engagement level 0–1
    terrain_type: str            # Dream Map terrain recommendation
    n_utterances: int


def sentiment_to_terrain(sentiment: float) -> str:
    """
    Map a sentiment score to a Dream Map terrain type.

    Requirement 10, AC 3-4.

    Args:
        sentiment: Sentiment score in [-1, +1].

    Returns:
        Terrain type string for rendering.
    """
    if sentiment < -0.5:
        return "volcanic"
    elif sentiment < -0.1:
        return "wasteland"
    elif sentiment < 0.3:
        return "neutral"
    elif sentiment < 0.7:
        return "forest"
    else:
        return "celestial"


class EmotionAnalyzer:
    """
    On-device emotion analysis from speech audio using the BitNet emotion model.
    """

    def __init__(
        self,
        model: BitNetTransformer,
        device: Optional[torch.device] = None,
        sample_rate: int = 16000,
    ):
        self.model = model
        self.sample_rate = sample_rate
        self.device = device or (
            torch.device("mps") if torch.backends.mps.is_available()
            else torch.device("cuda") if torch.cuda.is_available()
            else torch.device("cpu")
        )
        self.model = self.model.to(self.device)
        self.model.eval()

        # Per-dimension sentiment trackers.
        self._sentiments: dict = {}

        logger.info("EmotionAnalyzer initialised on %s", self.device)

    def analyze(self, audio_bytes: bytes) -> EmotionVector:
        """
        Analyse the emotional content of a speech segment.

        Args:
            audio_bytes: Raw 16-bit PCM audio bytes at 16 kHz.

        Returns:
            EmotionVector with normalised emotion dimensions.
        """
        t0 = time.perf_counter()

        waveform = self._bytes_to_waveform(audio_bytes)
        features = self._extract_features(waveform)
        input_ids = self._features_to_tokens(features)

        with torch.no_grad():
            logits = self.model(input_ids.to(self.device))
            # Use mean pooling across the sequence dimension.
            pooled = logits.mean(dim=1)  # (1, vocab_size)
            # Map the first N_EMOTION_DIMS logits to emotion probabilities.
            emotion_logits = pooled[:, :N_EMOTION_DIMS]
            # Valence and other signed dimensions: tanh for [-1, +1].
            vals = torch.tanh(emotion_logits).squeeze(0).cpu().tolist()

        # Identify the dominant discrete emotion (dims 4–11).
        discrete_scores = vals[4:]
        dominant_idx = int(np.argmax(discrete_scores))
        dominant_emotion = EMOTION_DIMS[4 + dominant_idx]
        confidence = float(torch.softmax(
            torch.tensor(discrete_scores), dim=0
        ).max().item())

        latency_ms = (time.perf_counter() - t0) * 1000
        logger.debug("Emotion analysis latency: %.1f ms", latency_ms)

        return EmotionVector(
            values=vals,
            dominant_emotion=dominant_emotion,
            confidence=confidence,
            timestamp=time.time(),
        )

    def update_dimension_sentiment(
        self,
        dimension_id: str,
        emotion: EmotionVector,
        alpha: float = 0.3,
    ) -> ConversationSentiment:
        """
        Update the rolling sentiment for a conversation dimension.

        Args:
            dimension_id: Unique ID of the communication session.
            emotion:       Latest emotion vector from an utterance.
            alpha:         EMA smoothing factor (0 = no update, 1 = instant).

        Returns:
            Updated ConversationSentiment for the dimension.
        """
        if dimension_id not in self._sentiments:
            self._sentiments[dimension_id] = ConversationSentiment(
                dimension_id=dimension_id,
                rolling_sentiment=emotion.valence,
                heat_level=emotion.arousal,
                terrain_type=sentiment_to_terrain(emotion.valence),
                n_utterances=0,
            )

        state = self._sentiments[dimension_id]
        state.rolling_sentiment = (
            alpha * emotion.valence + (1 - alpha) * state.rolling_sentiment
        )
        state.heat_level = (
            alpha * emotion.arousal + (1 - alpha) * state.heat_level
        )
        state.terrain_type = sentiment_to_terrain(state.rolling_sentiment)
        state.n_utterances += 1

        return state

    def get_dimension_sentiment(
        self, dimension_id: str
    ) -> Optional[ConversationSentiment]:
        """Return the current sentiment state for a dimension."""
        return self._sentiments.get(dimension_id)

    # ─────────────────────────────────────────────────────────────────────────
    # Internal helpers
    # ─────────────────────────────────────────────────────────────────────────

    def _bytes_to_waveform(self, audio_bytes: bytes) -> np.ndarray:
        samples = np.frombuffer(audio_bytes, dtype=np.int16)
        return samples.astype(np.float32) / 32768.0

    def _extract_features(self, waveform: np.ndarray) -> np.ndarray:
        """Extract MFCC-like features from waveform."""
        n_fft = 512
        hop = 160
        n_mfcc = 40

        frames = []
        for start in range(0, max(len(waveform) - n_fft, 1), hop):
            frame = waveform[start : start + n_fft]
            if len(frame) < n_fft:
                frame = np.pad(frame, (0, n_fft - len(frame)))
            windowed = frame * np.hanning(n_fft)
            spectrum = np.abs(np.fft.rfft(windowed))[:n_mfcc]
            frames.append(np.log(spectrum + 1e-8))

        if not frames:
            frames = [np.zeros(n_mfcc)]

        return np.array(frames, dtype=np.float32)

    def _features_to_tokens(self, features: np.ndarray) -> torch.Tensor:
        """Quantise features to discrete token IDs."""
        f_min, f_max = features.min(), features.max()
        if f_max > f_min:
            norm = (features - f_min) / (f_max - f_min)
        else:
            norm = np.zeros_like(features)

        # Clip to the model's vocabulary and positional embedding limits.
        max_token = self.model.vocab_size - 1
        max_seq = self.model.pos_emb.num_embeddings
        tokens = (norm * max_token).astype(np.int64).flatten()[:max_seq]
        if len(tokens) == 0:
            tokens = np.array([0], dtype=np.int64)

        return torch.tensor([tokens.tolist()], dtype=torch.long)
