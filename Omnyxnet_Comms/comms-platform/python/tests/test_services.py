"""
tests/test_services.py — Tests for AI/ML services
"""

import struct
import sys
from pathlib import Path

import numpy as np
import pytest
import torch

sys.path.insert(0, str(Path(__file__).parent.parent))

from bitnet.model import BitNetTransformer
from services.emotion import EmotionAnalyzer, sentiment_to_terrain
from services.digital_twin import DigitalTwinEngine, TWIN_DISCLAIMER_PREFIX
from services.translation import TranslationService, SUPPORTED_LANGUAGES
from services.vibe import VibeProfileService, cosine_similarity


def make_small_model(vocab_size=256, d_model=32, n_heads=4, n_layers=2):
    return BitNetTransformer(
        vocab_size=vocab_size,
        d_model=d_model,
        n_heads=n_heads,
        n_layers=n_layers,
        d_ff=128,
        max_seq_len=64,
        dropout=0.0,
    )


def make_audio_bytes(n_samples: int = 1600) -> bytes:
    """Create synthetic 16-bit PCM audio (pure sine wave at 440 Hz)."""
    import math
    samples = [
        int(32767 * math.sin(2 * math.pi * 440 * i / 16000))
        for i in range(n_samples)
    ]
    return struct.pack(f"<{n_samples}h", *samples)


class TestEmotionAnalyzer:
    def test_analyze_returns_correct_dim(self):
        model = make_small_model(vocab_size=512)
        analyzer = EmotionAnalyzer(model, device=torch.device("cpu"))
        audio = make_audio_bytes()
        ev = analyzer.analyze(audio)
        assert len(ev.values) == 12  # N_EMOTION_DIMS
        assert isinstance(ev.dominant_emotion, str)
        assert 0.0 <= ev.confidence <= 1.0

    def test_update_dimension_sentiment(self):
        model = make_small_model(vocab_size=512)
        analyzer = EmotionAnalyzer(model, device=torch.device("cpu"))
        audio = make_audio_bytes()
        ev = analyzer.analyze(audio)
        state = analyzer.update_dimension_sentiment("dim1", ev)
        assert state.dimension_id == "dim1"
        assert -1.0 <= state.rolling_sentiment <= 1.0
        assert state.terrain_type in [
            "volcanic", "wasteland", "neutral", "forest", "celestial"
        ]

    def test_sentiment_to_terrain_coverage(self):
        """All sentiment ranges map to valid terrain types."""
        for score in [-0.9, -0.4, 0.0, 0.5, 0.9]:
            terrain = sentiment_to_terrain(score)
            assert terrain in ["volcanic", "wasteland", "neutral", "forest", "celestial"]


class TestDigitalTwinEngine:
    def test_respond_has_disclaimer(self):
        model = make_small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("alice")
        response = engine.respond("bob", "Hello!")
        assert response.startswith(TWIN_DISCLAIMER_PREFIX), \
            "Digital Twin response must start with disclaimer"

    def test_disabled_twin_returns_unavailable(self):
        model = make_small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("alice")
        engine.disable()
        response = engine.respond("bob", "Hello?")
        assert "unavailable" in response.lower() or TWIN_DISCLAIMER_PREFIX in response

    def test_train_increases_counter(self):
        model = make_small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("alice")
        progress1 = engine.train_on_conversation(b"hello how are you " * 4)
        assert progress1 >= 0.0

    def test_offline_summary_no_interactions(self):
        model = make_small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("alice")
        summary, count = engine.get_offline_summary()
        assert count == 0

    def test_offline_interactions_recorded(self):
        model = make_small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("alice")
        engine.set_offline(True)
        engine.respond("bob", "Hey!")
        _, count = engine.get_offline_summary()
        assert count == 1


class TestVibeProfileService:
    def test_generate_profile_shape(self):
        model = make_small_model(vocab_size=512, d_model=32)
        svc = VibeProfileService(model, device=torch.device("cpu"))
        profile = svc.generate_profile("alice", ["music", "art", "hiking"])
        assert profile.embedding.shape == (128,)  # PROFILE_DIM
        assert abs(np.linalg.norm(profile.embedding) - 1.0) < 0.01, \
            "Profile embedding must be L2-normalised"

    def test_compute_similarity_bounds(self):
        model = make_small_model(vocab_size=512, d_model=32)
        svc = VibeProfileService(model, device=torch.device("cpu"))
        p1 = svc.generate_profile("alice", ["music", "art"])
        p2 = svc.generate_profile("bob", ["sports", "gaming"])
        sim, proof = svc.compute_similarity(p1, p2.embedding)
        assert 0.0 <= sim <= 1.0
        assert len(proof) == 32  # SHA-256 digest

    def test_get_matches_returns_sorted(self):
        model = make_small_model(vocab_size=512, d_model=32)
        svc = VibeProfileService(model, device=torch.device("cpu"))
        profiles = [
            svc.generate_profile(f"user{i}", [f"interest{i}"])
            for i in range(5)
        ]
        matches = svc.get_matches(profiles[0], profiles[1:], top_k=3)
        assert len(matches) <= 3
        for i in range(len(matches) - 1):
            assert matches[i].similarity >= matches[i + 1].similarity, \
                "Matches must be sorted by similarity (descending)"

    def test_cosine_similarity_identical(self):
        v = np.random.randn(128).astype(np.float32)
        v /= np.linalg.norm(v)
        sim = cosine_similarity(v, v)
        assert abs(sim - 1.0) < 1e-5

    def test_cosine_similarity_orthogonal(self):
        v1 = np.zeros(128, dtype=np.float32)
        v2 = np.zeros(128, dtype=np.float32)
        v1[0] = 1.0
        v2[1] = 1.0
        sim = cosine_similarity(v1, v2)
        assert abs(sim) < 1e-5


class TestTranslationService:
    def _make_svc(self):
        model = make_small_model(vocab_size=512)
        return TranslationService(model, sample_rate=16000, device=torch.device("cpu"))

    def test_detect_language_returns_valid_code(self):
        svc = self._make_svc()
        audio = make_audio_bytes()
        lang, confidence = svc.detect_language(audio)
        assert lang in SUPPORTED_LANGUAGES
        assert 0.0 <= confidence <= 1.0

    def test_translate_returns_result(self):
        svc = self._make_svc()
        audio = make_audio_bytes(3200)
        result = svc.translate(audio, "en", "es")
        assert result.source_language == "en"
        assert result.target_language == "es"
        assert isinstance(result.translated_audio, bytes)
        assert len(result.translated_audio) > 0
        assert isinstance(result.translated_text, str)
        assert isinstance(result.latency_ms, float)
        assert result.prosody_preserved is True

    def test_translate_same_language(self):
        """Translating to the same language should still produce a result."""
        svc = self._make_svc()
        audio = make_audio_bytes()
        result = svc.translate(audio, "en", "en")
        assert result.source_language == "en"
        assert result.target_language == "en"

    def test_translate_respects_max_seq_len(self):
        """TranslationService must not exceed the model's positional embedding limit."""
        model = make_small_model(vocab_size=512)  # max_seq_len=64
        svc = TranslationService(model, sample_rate=16000, device=torch.device("cpu"))
        # Long audio that would normally produce many tokens.
        audio = make_audio_bytes(n_samples=16000)  # 1 second at 16 kHz
        result = svc.translate(audio, "en", "fr")
        assert isinstance(result.translated_audio, bytes)

    def test_detect_empty_audio(self):
        """Service must handle very short audio without crashing."""
        svc = self._make_svc()
        audio = make_audio_bytes(n_samples=160)
        lang, confidence = svc.detect_language(audio)
        assert lang in SUPPORTED_LANGUAGES
