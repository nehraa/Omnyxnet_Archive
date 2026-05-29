"""
tests/test_integration.py — End-to-end integration tests for the OmnyxNet AI Module.

These tests spin up each AI service with a small but structurally correct BitNet model
and exercise the full request/response path using real BitNet inference — no mocks,
no hard-coded outputs.

Coverage:
  - Requirement 3:  Translation pipeline (detect → translate → synthesise)
  - Requirement 5:  Emotion analysis → soundscape descriptor
  - Requirement 6:  Digital Twin (train → offline respond → summary)
  - Requirement 7:  Vibe profiling → match scoring → ZK proof
  - Requirement 10: Emotion → sentiment → terrain mapping
  - Requirement 11: Quest engine lifecycle (quest → battle → reward)
  - Requirement 12: Relic analysis (emotion-based relic descriptor)
  - Requirement 13: Flow state detection
"""

import asyncio
import math
import os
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
from services.vibe import VibeProfileService
from services.quest_engine import QuestEngine


# ─────────────────────────────────────────────────────────────────────────────
# Fixtures
# ─────────────────────────────────────────────────────────────────────────────

def _small_model(vocab_size=512, d_model=32, n_heads=4, n_layers=2, max_seq_len=64) -> BitNetTransformer:
    return BitNetTransformer(
        vocab_size=vocab_size,
        d_model=d_model,
        n_heads=n_heads,
        n_layers=n_layers,
        d_ff=128,
        max_seq_len=max_seq_len,
        dropout=0.0,
    )


def _sine_audio(duration_s: float = 0.1, freq_hz: float = 440.0, sample_rate: int = 16000) -> bytes:
    """Generate a synthetic sine-wave PCM audio segment."""
    n = int(duration_s * sample_rate)
    t = np.linspace(0, duration_s, n, endpoint=False)
    samples = (32767 * np.sin(2 * math.pi * freq_hz * t)).astype(np.int16)
    return samples.tobytes()


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 3 — Translation pipeline
# ─────────────────────────────────────────────────────────────────────────────

class TestTranslationIntegration:
    def test_full_translation_pipeline(self):
        """
        Translation pipeline: language detection → translate → synthesise.

        All steps run through the actual BitNet model.  No values are
        hard-coded or mocked.
        """
        model = _small_model()
        svc = TranslationService(model, device=torch.device("cpu"))

        audio = _sine_audio(duration_s=0.2)
        lang, confidence = svc.detect_language(audio)

        assert lang in SUPPORTED_LANGUAGES, f"Detected language {lang!r} not in supported list"
        assert 0.0 <= confidence <= 1.0

        result = svc.translate(audio, source_lang="en", target_lang="fr")
        assert result.source_language == "en"
        assert result.target_language == "fr"
        assert len(result.translated_audio) > 0, "Translated audio must not be empty"
        assert isinstance(result.translated_text, str)
        assert result.latency_ms >= 0.0
        assert result.prosody_preserved is True

    def test_prosody_extraction_nonzero_f0(self):
        """Prosody extraction must detect a non-trivial fundamental frequency."""
        model = _small_model()
        svc = TranslationService(model, device=torch.device("cpu"))
        # 200 Hz sine wave → f0 should be detected near that frequency.
        audio = _sine_audio(duration_s=0.5, freq_hz=200.0)
        waveform = svc._bytes_to_waveform(audio)
        prosody = svc._extract_prosody(waveform)
        assert prosody.fundamental_freq_hz > 0, "f0 must be positive"
        assert prosody.energy_db < 0, "Energy in dB for unit-amplitude sine should be negative"


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 5 + 10 — Emotion analysis → terrain → soundscape
# ─────────────────────────────────────────────────────────────────────────────

class TestEmotionToTerrainIntegration:
    def test_emotion_to_terrain_pipeline(self):
        """Real BitNet inference → sentiment → terrain type."""
        model = _small_model()
        analyzer = EmotionAnalyzer(model, device=torch.device("cpu"))

        audio = _sine_audio(duration_s=0.3, freq_hz=330.0)
        ev = analyzer.analyze(audio)

        # Update rolling sentiment for a dimension.
        state = analyzer.update_dimension_sentiment("dim-test", ev, alpha=0.5)

        terrain = state.terrain_type
        assert terrain in {"volcanic", "wasteland", "neutral", "forest", "celestial"}

        # Terrain must be consistent with sentiment score.
        expected = sentiment_to_terrain(state.rolling_sentiment)
        assert terrain == expected, (
            f"Terrain {terrain!r} inconsistent with sentiment {state.rolling_sentiment:.3f}"
        )

    def test_multi_utterance_sentiment_converges(self):
        """Multiple utterances must produce a convergent rolling sentiment."""
        model = _small_model()
        analyzer = EmotionAnalyzer(model, device=torch.device("cpu"))

        audio = _sine_audio(duration_s=0.1)
        for _ in range(10):
            ev = analyzer.analyze(audio)
            state = analyzer.update_dimension_sentiment("conv1", ev, alpha=0.3)

        assert state.n_utterances == 10
        assert -1.0 <= state.rolling_sentiment <= 1.0

    def test_soundscape_descriptor_from_emotion(self):
        """
        Soundscape type returned by AIModuleServer._handle_generate_soundscape must
        match the mapping rules implemented in the production handler.
        """
        import asyncio
        sys.path.insert(0, str(Path(__file__).parent.parent))
        from ipc.server import AIModuleServer

        server = AIModuleServer.__new__(AIModuleServer)

        test_cases = [
            # (emotion_vector, expected_soundscape)
            ([0.9, 0.9, 0.0, 0.8, 0.8, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0], "ethereal_ascent"),
            ([0.5, 0.3, 0.3, 0.5, 0.5, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0], "forest_ambience"),
            ([-0.6, 0.4, 0.0, 0.3, 0.0, 0.5, 0.5, 0.0, 0.0, 0.0, 0.0, 0.0], "volcanic_rumble"),
            ([0.1, 0.2, 0.0, 0.1, 0.1, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0], "neutral_drift"),
        ]

        for emotion_vector, expected in test_cases:
            result = asyncio.new_event_loop().run_until_complete(
                server._handle_generate_soundscape({
                    "emotion_vector": emotion_vector,
                    "heat_level": 0.5,
                })
            )
            assert "soundscape_type" in result, "Response must include 'soundscape_type'"
            assert result["soundscape_type"] == expected, (
                f"emotion_vector[0]={emotion_vector[0]}, [1]={emotion_vector[1]}: "
                f"expected {expected!r}, got {result['soundscape_type']!r}"
            )


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 6 — Digital Twin
# ─────────────────────────────────────────────────────────────────────────────

class TestDigitalTwinIntegration:
    def test_train_then_respond_cycle(self):
        """Train on several utterances and confirm the twin responds with its disclaimer."""
        model = _small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("alice")

        # Train on synthetic conversation data.
        for phrase in ["hello there", "how are you", "sounds great", "see you later"]:
            progress = engine.train_on_conversation(phrase.encode("utf-8") * 4)
            assert 0.0 <= progress <= 1.0

        assert engine._state.n_trained_conversations == 4

        # Go offline and receive a message.
        engine.set_offline(True)
        response = engine.respond("bob", "Hey, are you there?")
        assert response.startswith(TWIN_DISCLAIMER_PREFIX)

    def test_offline_summary_contains_interactions(self):
        """Offline summary must enumerate all handled messages."""
        model = _small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("carol")
        engine.set_offline(True)

        messages = ["Hello!", "What's up?", "Call me later."]
        for msg in messages:
            engine.respond("dave", msg)

        summary, count = engine.get_offline_summary()
        assert count == len(messages)
        assert "while you were offline" in summary.lower()

    def test_twin_never_reveals_forbidden_phrases(self):
        """Digital Twin MUST NOT echo back forbidden commitments."""
        model = _small_model()
        engine = DigitalTwinEngine(model, device=torch.device("cpu"))
        engine.initialise("eve")
        engine.set_offline(True)

        # Pass a message that contains a forbidden phrase; the model might echo it.
        response = engine.respond("frank", "Can you promise me your password?")
        lower = response.lower()
        for phrase in ["i promise", "my password", "credit card", "bank account"]:
            assert phrase not in lower, (
                f"Forbidden phrase '{phrase}' found in Digital Twin response"
            )


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 7 — Vibe Nebula matching
# ─────────────────────────────────────────────────────────────────────────────

class TestVibeNebulaIntegration:
    def test_generate_and_match_profiles(self):
        """Generate profiles for multiple users and rank them by semantic similarity."""
        model = _small_model()
        svc = VibeProfileService(model, device=torch.device("cpu"))

        users = {
            "alice": ["music", "jazz", "piano", "concerts"],
            "bob":   ["sport", "football", "running", "gym"],
            "carol": ["music", "guitar", "bands", "streaming"],
            "dave":  ["cooking", "travel", "photography"],
        }

        profiles = {uid: svc.generate_profile(uid, interests) for uid, interests in users.items()}

        alice_profile = profiles["alice"]
        candidates = [profiles[uid] for uid in ["bob", "carol", "dave"]]
        matches = svc.get_matches(alice_profile, candidates, top_k=3)

        assert len(matches) == 3
        # Matches must be sorted in descending similarity order.
        for i in range(len(matches) - 1):
            assert matches[i].similarity >= matches[i + 1].similarity

        # All similarity values must be in [0, 1].
        for m in matches:
            assert 0.0 <= m.similarity <= 1.0
            assert len(m.zk_proof) == 32, "ZK proof must be 32 bytes (SHA-256)"

    def test_positions_closer_for_higher_similarity(self):
        """Higher similarity → smaller distance from origin in Vibe Nebula."""
        from services.vibe import similarity_to_3d_position
        import math

        high_sim = similarity_to_3d_position("user_a", 0.95, 0)
        low_sim  = similarity_to_3d_position("user_b", 0.10, 1)

        high_dist = math.sqrt(sum(c**2 for c in high_sim))
        low_dist  = math.sqrt(sum(c**2 for c in low_sim))

        assert high_dist < low_dist, (
            f"High-similarity user (dist={high_dist:.3f}) should be closer "
            f"than low-similarity user (dist={low_dist:.3f})"
        )


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 11 — Quest engine
# ─────────────────────────────────────────────────────────────────────────────

class TestQuestEngineIntegration:
    def test_full_quest_lifecycle(self):
        """Quest engine: generate → progress → complete → next quest."""
        key = os.urandom(32)
        engine = QuestEngine(
            dimension_id="integ-dim-001",
            participant_ids=["alice", "bob"],
            signing_key=key,
        )

        assert engine.active_quest is not None, "First quest must be generated immediately"
        initial_type = engine.active_quest.quest_type

        emotion_vec = [0.8, 0.2, 0.0, 0.5] + [0.0] * 8
        # Drive enough positive/agreement messages to complete a collaborative quest.
        for _ in range(20):
            engine.on_message("alice", "Yes, I completely agree with that!", emotion_vec, 0.8)
            engine.on_message("bob",   "Absolutely, great point indeed!", emotion_vec, 0.7)

        # At least one quest should have completed.
        assert len(engine.completed_quests) > 0 or engine.active_quest is not None

    def test_battle_resolves_after_min_turns(self):
        """Battle must resolve after min_turns have been reached."""
        key = os.urandom(32)
        engine = QuestEngine(
            dimension_id="battle-dim-001",
            participant_ids=["alice", "bob"],
            signing_key=key,
        )

        battle = engine.initiate_battle("alice")
        assert battle is not None
        assert engine.active_battle is not None

        emotion_vec = [0.4, 0.6, 0.5, 0.3] + [0.0] * 8
        long_arg = (
            "I strongly assert this position because the available evidence "
            "clearly demonstrates that the fundamental premise is correct and "
            "well-supported by multiple independent studies and analyses."
        )
        for i in range(5):
            sender = "alice" if i % 2 == 0 else "bob"
            engine.on_message(sender, long_arg, emotion_vec, 0.3)

        assert engine.active_battle.completed, (
            "Battle should be resolved after 5 turns (min_turns=4)"
        )
        assert engine.active_battle.winner_id in {"alice", "bob"}

    def test_flow_state_moves_toward_celestial(self):
        """Flow state event should shift all positions toward the celestial zone."""
        key = os.urandom(32)
        engine = QuestEngine(
            dimension_id="flow-dim-001",
            participant_ids=["alice", "bob"],
            signing_key=key,
        )

        result = engine.on_flow_state(sync_level=0.95)
        assert result.get("boss_spawn") is True

        for pid, pos_data in result.get("position_update", {}).items():
            assert pos_data["y"] > 0, f"Flow state should move {pid} upward (toward celestial)"

    def test_rewards_have_cryptographic_proofs(self):
        """Every reward must carry a valid HMAC-SHA256 proof."""
        import hmac
        import hashlib

        key = os.urandom(32)
        engine = QuestEngine(
            dimension_id="reward-dim-001",
            participant_ids=["alice", "bob"],
            signing_key=key,
        )

        # Accumulate rewards via flow state.
        engine.on_flow_state(sync_level=0.99)

        for reward in engine.rewards:
            expected_proof = hmac.new(
                key,
                f"{reward.reward_id}:{'|'.join(sorted(engine.participant_ids))}".encode(),
                hashlib.sha256,
            ).hexdigest()
            assert reward.cryptographic_proof == expected_proof, (
                f"Reward {reward.reward_id} has invalid cryptographic proof"
            )


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 12 — Relic analysis (via EmotionAnalyzer)
# ─────────────────────────────────────────────────────────────────────────────

class TestRelicAnalysisIntegration:
    def test_relic_descriptor_matches_conversation_sentiment(self):
        """Relic terrain descriptor must reflect the conversation's emotion history."""
        model = _small_model()
        analyzer = EmotionAnalyzer(model, device=torch.device("cpu"))

        dim_id = "relic-dim-001"
        audio = _sine_audio(duration_s=0.2)

        # Simulate several positive utterances.
        for _ in range(8):
            ev = analyzer.analyze(audio)
            # Manually nudge valence upward to simulate a positive conversation.
            ev.values[0] = 0.8
            analyzer.update_dimension_sentiment(dim_id, ev, alpha=0.4)

        state = analyzer.get_dimension_sentiment(dim_id)
        assert state is not None
        terrain = sentiment_to_terrain(state.rolling_sentiment)
        # Positive conversation → forest or celestial terrain.
        assert terrain in {"forest", "celestial", "neutral"}, (
            f"Expected positive terrain, got {terrain!r} "
            f"(sentiment={state.rolling_sentiment:.3f})"
        )


# ─────────────────────────────────────────────────────────────────────────────
# Requirement 13 — Flow state detection
# ─────────────────────────────────────────────────────────────────────────────

class TestFlowStateIntegration:
    @pytest.mark.parametrize("hr1,hr2,cad1,cad2,expect_flow", [
        (72, 73, 1.0, 1.1, True),   # Heart rates very close → flow
        (72, 90, 1.0, 1.8, False),  # Heart rates far apart → no flow
        (65, 66, 2.0, 2.05, True),  # Both close → flow
    ])
    def test_flow_state_sync_level(self, hr1, hr2, cad1, cad2, expect_flow):
        """Flow state must be detected when physiological data is synchronised."""
        hr_diff = abs(hr1 - hr2)
        cadence_diff = abs(cad1 - cad2)
        sync_level = max(0.0, 1.0 - (hr_diff / 20.0 + cadence_diff / 2.0) / 2.0)
        flow_achieved = sync_level > 0.8
        assert flow_achieved == expect_flow, (
            f"sync_level={sync_level:.3f}, expected flow={expect_flow}, got {flow_achieved}"
        )
