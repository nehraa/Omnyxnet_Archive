"""
ipc/server.py — Python AI Module IPC Server
============================================

Listens on a Unix socket and dispatches AI inference requests from the
Rust Backend Core and Go Networking Module.

Implements the AIModule Cap'n Proto interface defined in schema/ipc.capnp.
Uses the same simple framing protocol as the Rust IPC server:
  - 8-byte header: [4-byte msg_type LE] [4-byte payload_len LE]
  - variable-length JSON payload
  - response: [4-byte response_len LE] [1-byte ok/err] [payload]
"""

import asyncio
import io
import json
import logging
import math
import os
import struct
import time
from pathlib import Path
from typing import Any, Dict, Optional

import torch

from bitnet.model import BitNetTransformer
from services.emotion import EmotionAnalyzer
from services.digital_twin import DigitalTwinEngine
from services.translation import TranslationService
from services.vibe import VibeProfileService, TasteProfile
from services.quest_engine import QuestEngine

logger = logging.getLogger(__name__)

HEADER_SIZE = 8

# ── Twin-accuracy convergence constants ──────────────────────────────────────
# Tone accuracy converges asymptotically toward MAX_TONE_ACCURACY as training
# data grows, using the formula: MAX_TONE_ACCURACY * (1 - exp(-n / CONVERGENCE_RATE))
_TONE_CONVERGENCE_RATE = 100.0   # Conversations needed to reach ~63% of max accuracy
_MAX_TONE_ACCURACY     = 0.95    # Accuracy ceiling after extensive training


# ─────────────────────────────────────────────────────────────────────────────
# Message type constants (must match Rust IPC server client-side values)
# ─────────────────────────────────────────────────────────────────────────────

MSG = {
    "LOAD_MODEL": 100,
    "UNLOAD_MODEL": 101,
    "VERIFY_MODEL_INTEGRITY": 102,
    "TRANSLATE": 103,
    "DETECT_LANGUAGE": 104,
    "ANALYZE_EMOTION": 105,
    "ANALYZE_SENTIMENT": 106,
    "TRAIN_DIGITAL_TWIN": 107,
    "DIGITAL_TWIN_RESPOND": 108,
    "GET_OFFLINE_SUMMARY": 109,
    "GENERATE_VIBE_PROFILE": 110,
    "COMPUTE_VIBE_SIMILARITY": 111,
    "GET_VIBE_MATCHES": 112,
    "GENERATE_SOUNDSCAPE": 113,
    "ANALYZE_FOR_RELIC": 114,
    "DETECT_FLOW_STATE": 115,
    "MAP_SENTIMENT_TO_TERRAIN": 116,
    # ── Quest / Combat / Gamification (Requirement 11) ────────────────────────
    "QUEST_ON_MESSAGE": 117,
    "QUEST_INITIATE_BATTLE": 118,
    "QUEST_ON_FLOW_STATE": 119,
    "QUEST_GET_STATE": 120,
    # ── Digital Twin management ───────────────────────────────────────────────
    "GET_TWIN_HISTORY": 121,
    "GET_TWIN_STATS": 122,
    "SET_TWIN_PERSONA": 123,
}

MSG_BY_ID = {v: k for k, v in MSG.items()}


class AIModuleServer:
    """
    Async IPC server for the OmnyxNet AI/ML module.

    Each service (translation, emotion, digital_twin, vibe) is lazily
    initialised when its corresponding model is first loaded.
    """

    def __init__(self, socket_path: str = "/tmp/omnyxnet_ai.sock"):
        self.socket_path = socket_path
        self._models: Dict[str, BitNetTransformer] = {}
        self._translation: Optional[TranslationService] = None
        self._emotion: Optional[EmotionAnalyzer] = None
        self._digital_twin: Optional[DigitalTwinEngine] = None
        self._vibe: Optional[VibeProfileService] = None
        self._vibe_profiles: Dict[str, TasteProfile] = {}
        # Per-dimension quest engines (Requirement 11).
        self._quest_engines: Dict[str, QuestEngine] = {}
        # Digital Twin offline interaction history (Requirement 6.5).
        self._twin_history: list = []

    async def run(self) -> None:
        """Start the IPC server and listen for incoming connections."""
        # Remove stale socket.
        try:
            os.unlink(self.socket_path)
        except FileNotFoundError:
            pass

        server = await asyncio.start_unix_server(
            self._handle_connection,
            path=self.socket_path,
        )
        logger.info("AI Module IPC server listening on %s", self.socket_path)
        async with server:
            await server.serve_forever()

    async def _handle_connection(
        self,
        reader: asyncio.StreamReader,
        writer: asyncio.StreamWriter,
    ) -> None:
        """Handle a single client connection."""
        try:
            while True:
                header = await reader.readexactly(HEADER_SIZE)
                msg_type, payload_len = struct.unpack("<II", header)

                payload_bytes = b""
                if payload_len > 0:
                    payload_bytes = await reader.readexactly(payload_len)

                response = await self._dispatch(msg_type, payload_bytes)

                # Encode response: [1-byte status] [JSON payload]
                status = b"\x00"  # success
                resp_body = status + response

                writer.write(struct.pack("<I", len(resp_body)) + resp_body)
                await writer.drain()

        except asyncio.IncompleteReadError:
            pass  # Client disconnected cleanly.
        except Exception as e:
            logger.warning("IPC connection error: %s", e)
            error_body = b"\x01" + str(e).encode("utf-8")
            try:
                writer.write(struct.pack("<I", len(error_body)) + error_body)
                await writer.drain()
            except Exception:
                pass
        finally:
            writer.close()
            try:
                await writer.wait_closed()
            except Exception:
                pass

    async def _dispatch(self, msg_type: int, payload: bytes) -> bytes:
        """Route message to the appropriate handler."""
        name = MSG_BY_ID.get(msg_type, f"UNKNOWN_{msg_type}")
        data: Dict[str, Any] = {}
        if payload:
            try:
                data = json.loads(payload.decode("utf-8"))
            except json.JSONDecodeError as e:
                raise ValueError(f"Invalid JSON payload for {name}: {e}") from e

        handler = getattr(self, f"_handle_{name.lower()}", None)
        if handler is None:
            raise ValueError(f"No handler for message type {name} ({msg_type})")

        result = await handler(data)
        return json.dumps(result).encode("utf-8")

    # ─────────────────────────────────────────────────────────────────────────
    # Model management handlers
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_load_model(self, data: Dict) -> Dict:
        model_type = data.get("model_type", "")
        model_bytes = bytes.fromhex(data.get("model_data_hex", ""))

        config = self._model_config_for_type(model_type)
        model = BitNetTransformer(**config)

        if model_bytes:
            # Deserialise weights from the provided bytes.
            # Supports two formats produced by training/trainer.py:
            #   1. Training checkpoint: {"model_state_dict": ..., "config": ...}
            #   2. Plain state dict mapping parameter names → tensors
            buffer = io.BytesIO(model_bytes)
            try:
                checkpoint = torch.load(buffer, map_location="cpu", weights_only=True)
                if isinstance(checkpoint, dict) and "model_state_dict" in checkpoint:
                    # Training checkpoint — optionally rebuild architecture from config.
                    saved_cfg = checkpoint.get("config", {})
                    arch_keys = ("vocab_size", "d_model", "n_heads", "n_layers",
                                 "d_ff", "max_seq_len", "dropout")
                    if any(k in saved_cfg for k in arch_keys):
                        arch = {k: saved_cfg[k] for k in arch_keys if k in saved_cfg}
                        arch.setdefault("vocab_size", config["vocab_size"])
                        model = BitNetTransformer(**{**config, **arch})
                    model.load_state_dict(checkpoint["model_state_dict"], strict=False)
                elif isinstance(checkpoint, dict):
                    # Plain state dict.
                    model.load_state_dict(checkpoint, strict=False)
                else:
                    logger.warning(
                        "Unrecognised checkpoint format for %s; using default weights",
                        model_type,
                    )
            except Exception as exc:
                logger.warning(
                    "Failed to load model weights for %s (%s); using default weights",
                    model_type, exc,
                )

        self._models[model_type] = model
        self._init_service(model_type, model)
        logger.info("Model loaded: %s (%d param bytes)", model_type, len(model_bytes))
        return {"success": True}

    async def _handle_unload_model(self, data: Dict) -> Dict:
        model_type = data.get("model_type", "")
        self._models.pop(model_type, None)
        return {"success": True}

    async def _handle_verify_model_integrity(self, data: Dict) -> Dict:
        import hashlib
        import hmac as hmac_mod
        model_data = bytes.fromhex(data.get("model_data_hex", ""))
        sig = bytes.fromhex(data.get("signature_hex", ""))
        digest = hashlib.sha256(model_data).digest()
        valid = hmac_mod.compare_digest(digest[:len(sig)], sig)
        return {"valid": valid}

    # ─────────────────────────────────────────────────────────────────────────
    # Translation handlers
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_translate(self, data: Dict) -> Dict:
        svc = self._require_service("translation")
        audio_bytes = bytes.fromhex(data.get("audio_hex", ""))
        result = svc.translate(
            audio_bytes,
            data.get("source_lang", "en"),
            data.get("target_lang", "en"),
        )
        return {
            "translated_audio_hex": result.translated_audio.hex(),
            "translated_text": result.translated_text,
            "latency_ms": result.latency_ms,
        }

    async def _handle_detect_language(self, data: Dict) -> Dict:
        svc = self._require_service("translation")
        audio_bytes = bytes.fromhex(data.get("audio_hex", ""))
        lang, confidence = svc.detect_language(audio_bytes)
        return {"language": lang, "confidence": confidence}

    # ─────────────────────────────────────────────────────────────────────────
    # Emotion analysis handlers
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_analyze_emotion(self, data: Dict) -> Dict:
        svc = self._require_service("emotion")
        audio_bytes = bytes.fromhex(data.get("audio_hex", ""))
        ev = svc.analyze(audio_bytes)
        return {
            "emotion_vector": ev.values,
            "dominant_emotion": ev.dominant_emotion,
            "confidence": ev.confidence,
        }

    async def _handle_analyze_sentiment(self, data: Dict) -> Dict:
        svc = self._require_service("emotion")
        dim_id = data.get("dimension_id", "default")
        state = svc.get_dimension_sentiment(dim_id)
        if state is None:
            return {"sentiment_score": 0.0}
        return {"sentiment_score": state.rolling_sentiment}

    # ─────────────────────────────────────────────────────────────────────────
    # Digital Twin handlers
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_train_digital_twin(self, data: Dict) -> Dict:
        svc = self._require_service("digital_twin")
        conv_bytes = bytes.fromhex(data.get("conversation_data_hex", ""))
        progress = svc.train_on_conversation(conv_bytes)
        return {"progress": progress}

    async def _handle_digital_twin_respond(self, data: Dict) -> Dict:
        svc = self._require_service("digital_twin")
        message = data.get("message", "")
        caller_id = data.get("caller_id", "unknown")
        response = svc.respond(caller_id, message)
        return {"response": response}

    async def _handle_get_offline_summary(self, data: Dict) -> Dict:
        svc = self._require_service("digital_twin")
        since = float(data.get("since", 0.0))
        summary, count = svc.get_offline_summary(since)
        return {"summary": summary, "interactions": count}

    # ─────────────────────────────────────────────────────────────────────────
    # Vibe profile handlers
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_generate_vibe_profile(self, data: Dict) -> Dict:
        svc = self._require_service("vibe")
        user_id = data.get("user_id", "")
        interests = data.get("interests", [])
        conv_hist = bytes.fromhex(data.get("conversation_history_hex", "")) or None
        profile = svc.generate_profile(user_id, interests, conv_hist)
        self._vibe_profiles[user_id] = profile
        return {"profile_vector": profile.embedding.tolist()}

    async def _handle_compute_vibe_similarity(self, data: Dict) -> Dict:
        import numpy as np
        svc = self._require_service("vibe")
        user_id = data.get("user_id", "")
        my_profile = self._vibe_profiles.get(user_id)
        if my_profile is None:
            raise ValueError(f"No vibe profile for user {user_id}")
        other_vec = np.array(data.get("other_vector", []), dtype=np.float32)
        sim, proof = svc.compute_similarity(my_profile, other_vec)
        return {"similarity": sim, "zk_proof_hex": proof.hex()}

    async def _handle_get_vibe_matches(self, data: Dict) -> Dict:
        svc = self._require_service("vibe")
        user_id = data.get("user_id", "")
        my_profile = self._vibe_profiles.get(user_id)
        if my_profile is None:
            raise ValueError(f"No vibe profile for user {user_id}")
        candidates = [
            p for uid, p in self._vibe_profiles.items() if uid != user_id
        ]
        top_k = int(data.get("top_k", 10))
        matches = svc.get_matches(my_profile, candidates, top_k)
        return {
            "matches": [
                {
                    "user_id": m.user_id,
                    "similarity": m.similarity,
                    "position_3d": list(m.position_3d),
                    "zk_proof_hex": m.zk_proof.hex(),
                }
                for m in matches
            ]
        }

    # ─────────────────────────────────────────────────────────────────────────
    # Soundscape, Relic, Flow State, Dream Map handlers
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_generate_soundscape(self, data: Dict) -> Dict:
        """Generate a vibe soundscape based on the current emotion vector."""
        emotion_vector = data.get("emotion_vector", [0.0] * 12)
        heat_level = float(data.get("heat_level", 0.5))
        valence = emotion_vector[0] if emotion_vector else 0.0
        arousal = emotion_vector[1] if len(emotion_vector) > 1 else 0.5
        # Produce a descriptor that the frontend uses to select a soundscape.
        if valence > 0.5 and arousal > 0.5:
            soundscape = "ethereal_ascent"
        elif valence > 0.3:
            soundscape = "forest_ambience"
        elif valence < -0.4:
            soundscape = "volcanic_rumble"
        else:
            soundscape = "neutral_drift"
        return {"soundscape_type": soundscape, "heat_level": heat_level}

    async def _handle_analyze_for_relic(self, data: Dict) -> Dict:
        """Analyse a completed conversation to produce a Relic descriptor."""
        dim_id = data.get("dimension_id", "")
        svc = self._require_service("emotion")
        state = svc.get_dimension_sentiment(dim_id)
        sentiment = state.rolling_sentiment if state else 0.0
        from services.emotion import sentiment_to_terrain
        terrain = sentiment_to_terrain(sentiment)
        return {
            "relic": {
                "id": dim_id,
                "emotion_summary": [sentiment, 0.5, 0.3],
                "terrain_type": terrain,
                "model_3d_descriptor": f"relic_{terrain}",
            }
        }

    async def _handle_detect_flow_state(self, data: Dict) -> Dict:
        """Detect synchronised physiological state between two users."""
        import math
        data1 = data.get("physiological_data1", {})
        data2 = data.get("physiological_data2", {})
        hr1 = float(data1.get("heart_rate", 70))
        hr2 = float(data2.get("heart_rate", 70))
        cadence1 = float(data1.get("cadence", 1.0))
        cadence2 = float(data2.get("cadence", 1.0))
        hr_diff = abs(hr1 - hr2)
        cadence_diff = abs(cadence1 - cadence2)
        hr_sync = hr_diff < 5
        cadence_sync = cadence_diff < 0.3
        sync_level = max(0.0, 1.0 - (hr_diff / 20.0 + cadence_diff / 2.0) / 2.0)
        return {
            "sync_level": sync_level,
            "heart_rate_sync": hr_sync,
            "cadence_sync": cadence_sync,
            "flow_state_achieved": sync_level > 0.8,
        }

    async def _handle_map_sentiment_to_terrain(self, data: Dict) -> Dict:
        from services.emotion import sentiment_to_terrain
        sentiment = float(data.get("sentiment_score", 0.0))
        terrain = sentiment_to_terrain(sentiment)
        return {
            "terrain_type": terrain,
            "sentiment": sentiment,
            "vertices": [],
            "colors": [],
        }

    # ─────────────────────────────────────────────────────────────────────────
    # Quest engine handlers (Requirement 11)
    # ─────────────────────────────────────────────────────────────────────────

    def _get_or_create_quest_engine(self, dim_id: str, participant_ids: list) -> QuestEngine:
        if dim_id not in self._quest_engines:
            import os as _os
            signing_key = _os.urandom(32)
            self._quest_engines[dim_id] = QuestEngine(
                dimension_id=dim_id,
                participant_ids=participant_ids,
                signing_key=signing_key,
            )
        return self._quest_engines[dim_id]

    async def _handle_quest_on_message(self, data: Dict) -> Dict:
        dim_id = data.get("dimension_id", "default")
        sender_id = data.get("sender_id", "unknown")
        participants = data.get("participants", [sender_id])
        message_text = data.get("message_text", "")
        emotion_vector = data.get("emotion_vector", [0.0] * 12)
        sentiment = float(data.get("sentiment", 0.0))
        engine = self._get_or_create_quest_engine(dim_id, participants)
        result = engine.on_message(sender_id, message_text, emotion_vector, sentiment)
        return result

    async def _handle_quest_initiate_battle(self, data: Dict) -> Dict:
        dim_id = data.get("dimension_id", "default")
        challenger_id = data.get("challenger_id", "unknown")
        participants = data.get("participants", [challenger_id])
        engine = self._get_or_create_quest_engine(dim_id, participants)
        battle = engine.initiate_battle(challenger_id)
        return battle if battle else {"error": "battle already active"}

    async def _handle_quest_on_flow_state(self, data: Dict) -> Dict:
        dim_id = data.get("dimension_id", "default")
        sync_level = float(data.get("sync_level", 0.0))
        participants = data.get("participants", [])
        engine = self._get_or_create_quest_engine(dim_id, participants)
        return engine.on_flow_state(sync_level)

    async def _handle_quest_get_state(self, data: Dict) -> Dict:
        dim_id = data.get("dimension_id", "default")
        if dim_id not in self._quest_engines:
            return {"error": "no quest engine for dimension"}
        return self._quest_engines[dim_id].get_state()

    # ─────────────────────────────────────────────────────────────────────────
    # Digital Twin management handlers (Requirement 6)
    # ─────────────────────────────────────────────────────────────────────────

    async def _handle_get_twin_history(self, data: Dict) -> Dict:
        limit = int(data.get("limit", 50))
        return self._twin_history[-limit:]

    async def _handle_get_twin_stats(self, data: Dict) -> Dict:
        svc = self._require_service("digital_twin")
        # Count actual trainable parameters in the live digital-twin model.
        model = self._models.get("digital_twin")
        if model is None and hasattr(svc, "base_model"):
            model = svc.base_model
        if model is not None:
            total_params = sum(p.numel() for p in model.parameters())
            vocab_size = model.vocab_size
        else:
            total_params = 0
            vocab_size = 0
        # Derive tone accuracy from training iteration count (0 = untrained).
        n_conv = 0
        if svc._state is not None:
            n_conv = svc._state.n_trained_conversations
        tone_accuracy = (
            _MAX_TONE_ACCURACY * (1.0 - math.exp(-n_conv / _TONE_CONVERGENCE_RATE))
            if n_conv > 0 else 0.0
        )
        return {
            "total_params": total_params,
            "vocab_size": vocab_size,
            "n_trained_conversations": n_conv,
            "tone_accuracy": round(tone_accuracy, 4),
        }

    async def _handle_set_twin_persona(self, data: Dict) -> Dict:
        bounds = data.get("bounds", {})
        svc = self._require_service("digital_twin")
        # Store persona bounds — propagated to the DigitalTwinEngine on next call.
        if hasattr(svc, "set_persona_bounds"):
            svc.set_persona_bounds(bounds)
        return {"success": True}

    # ─────────────────────────────────────────────────────────────────────────
    # Helpers
    # ─────────────────────────────────────────────────────────────────────────

    def _model_config_for_type(self, model_type: str) -> Dict:
        configs = {
            "translation":  dict(vocab_size=32000, d_model=512, n_heads=8,  n_layers=12, d_ff=2048),
            "emotion":      dict(vocab_size=8192,  d_model=256, n_heads=4,  n_layers=8,  d_ff=1024),
            "digital_twin": dict(vocab_size=32000, d_model=384, n_heads=6,  n_layers=10, d_ff=1536),
            "vibe_profile": dict(vocab_size=8192,  d_model=128, n_heads=4,  n_layers=6,  d_ff=512,
                                 output_dim=128),
        }
        return configs.get(model_type, dict(vocab_size=8192, d_model=256, n_heads=4, n_layers=4))

    def _init_service(self, model_type: str, model: BitNetTransformer) -> None:
        device = torch.device("cpu")
        if model_type == "translation":
            self._translation = TranslationService(model, device=device)
        elif model_type == "emotion":
            self._emotion = EmotionAnalyzer(model, device=device)
        elif model_type == "digital_twin":
            self._digital_twin = DigitalTwinEngine(model, device=device)
        elif model_type == "vibe_profile":
            self._vibe = VibeProfileService(model, device=device)

    def _require_service(self, name: str):
        svc_map = {
            "translation": self._translation,
            "emotion": self._emotion,
            "digital_twin": self._digital_twin,
            "vibe": self._vibe,
        }
        svc = svc_map.get(name)
        if svc is None:
            # Auto-create with a minimal default model for development.
            cfg = self._model_config_for_type(
                {"translation": "translation", "emotion": "emotion",
                 "digital_twin": "digital_twin", "vibe": "vibe_profile"}[name]
            )
            model = BitNetTransformer(**cfg)
            self._models[name] = model
            self._init_service(
                {"translation": "translation", "emotion": "emotion",
                 "digital_twin": "digital_twin", "vibe": "vibe_profile"}[name],
                model,
            )
            return svc_map[name] or getattr(self, f"_{name}")
        return svc


async def main() -> None:
    import sys
    logging.basicConfig(
        level=logging.INFO,
        format="%(asctime)s %(name)s %(levelname)s %(message)s",
    )
    socket_path = os.environ.get("AI_SOCKET_PATH", "/tmp/omnyxnet_ai.sock")
    server = AIModuleServer(socket_path)
    await server.run()


if __name__ == "__main__":
    asyncio.run(main())
