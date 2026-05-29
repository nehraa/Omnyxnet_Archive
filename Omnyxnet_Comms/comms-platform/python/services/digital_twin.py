"""
services/digital_twin.py — Digital Twin Offline Proxy
======================================================

Implements Requirement 6: Digital Twin Offline Proxy.

The Digital Twin is an on-device BitNet language model that:
  1. Learns the user's vocabulary, tone, and response patterns while online.
  2. Responds to basic P2P pings when the user is offline.
  3. Provides a summary of offline interactions when the user returns.
  4. NEVER makes commitments or shares sensitive information.
  5. Clearly identifies itself as a Digital Twin (not the actual user).
  6. Can be disabled by the user.
"""

import json
import logging
import time
from dataclasses import dataclass, field, asdict
from pathlib import Path
from typing import Dict, List, Optional

import torch

from bitnet.model import BitNetTransformer

logger = logging.getLogger(__name__)

# Safety prefixes always prepended to Digital Twin responses.
TWIN_DISCLAIMER_PREFIX = "[DIGITAL TWIN — not the actual user] "

# Phrases the Digital Twin MUST NOT produce in its responses.
FORBIDDEN_OUTPUTS = [
    "i promise", "i commit", "i will definitely", "my password",
    "my address", "my phone", "my location", "social security",
    "credit card", "bank account",
]


@dataclass
class TwinInteraction:
    """A single offline interaction handled by the Digital Twin."""
    timestamp: float
    caller_id: str
    incoming_message: str
    twin_response: str


@dataclass
class TwinState:
    """Persistent state for the Digital Twin of a specific user."""
    user_id: str
    is_active: bool = True
    n_trained_conversations: int = 0
    offline_interactions: List[TwinInteraction] = field(default_factory=list)
    # Vocabulary statistics for personalisation.
    vocabulary_stats: Dict[str, int] = field(default_factory=dict)


class DigitalTwinEngine:
    """
    On-device Digital Twin engine using a personalised BitNet model.

    The engine maintains a lightweight personal model that is fine-tuned
    on the user's own conversation data using on-device compute only.
    """

    def __init__(
        self,
        base_model: BitNetTransformer,
        state_path: Optional[Path] = None,
        device: Optional[torch.device] = None,
    ):
        self.base_model = base_model
        self.device = device or torch.device("cpu")
        self.base_model = self.base_model.to(self.device)

        self.state_path = state_path
        self._state: Optional[TwinState] = None
        self._is_offline = False

        logger.info("DigitalTwinEngine initialised on %s", self.device)

    # ─────────────────────────────────────────────────────────────────────────
    # State management
    # ─────────────────────────────────────────────────────────────────────────

    def initialise(self, user_id: str) -> None:
        """Load or create Twin state for user_id."""
        if self.state_path and self.state_path.exists():
            try:
                data = json.loads(self.state_path.read_text(encoding="utf-8"))
                interactions = [
                    TwinInteraction(**i) for i in data.pop("offline_interactions", [])
                ]
                self._state = TwinState(**data)
                self._state.offline_interactions = interactions
                logger.info("Digital Twin state loaded for %s", user_id)
                return
            except Exception as e:
                logger.warning("Could not load Twin state: %s", e)

        self._state = TwinState(user_id=user_id)
        logger.info("Digital Twin state created for %s", user_id)

    def enable(self) -> None:
        """Enable the Digital Twin (default)."""
        if self._state:
            self._state.is_active = True

    def disable(self) -> None:
        """Disable the Digital Twin (Requirement 6, AC 8)."""
        if self._state:
            self._state.is_active = False
        logger.info("Digital Twin disabled")

    def set_offline(self, offline: bool) -> None:
        """
        Notify the engine whether the user is currently offline.

        When offline=True, incoming messages are answered by the Digital Twin.
        """
        self._is_offline = offline
        logger.info("Digital Twin offline mode: %s", offline)

    # ─────────────────────────────────────────────────────────────────────────
    # Training
    # ─────────────────────────────────────────────────────────────────────────

    def train_on_conversation(self, conversation_data: bytes) -> float:
        """
        Fine-tune the Digital Twin on new conversation data.

        Implements Requirement 6, AC 1 and 3 (on-device fine-tuning).

        Args:
            conversation_data: Serialised conversation bytes.

        Returns:
            Progress fraction in [0, 1] (cumulative training completeness).
        """
        if not self._state:
            raise RuntimeError("Digital Twin not initialised")

        # Parse conversation tokens (simplified: treat bytes as token IDs).
        token_bytes = conversation_data[:1024]  # Limit to 512 tokens
        if len(token_bytes) < 2:
            return float(self._state.n_trained_conversations) / 1000.0

        # Update vocabulary statistics.
        for byte_val in token_bytes:
            token = str(byte_val)
            self._state.vocabulary_stats[token] = (
                self._state.vocabulary_stats.get(token, 0) + 1
            )

        # Perform a single fine-tuning step on the base model.
        self.base_model.train()
        try:
            tokens = list(token_bytes)
            if len(tokens) < 2:
                return 0.0

            input_ids = torch.tensor([tokens[:-1]], dtype=torch.long).to(self.device)
            target_ids = torch.tensor([tokens[1:]], dtype=torch.long).to(self.device)

            optimizer = torch.optim.AdamW(self.base_model.parameters(), lr=5e-5)
            logits = self.base_model(input_ids)
            loss = torch.nn.functional.cross_entropy(
                logits.view(-1, self.base_model.vocab_size),
                target_ids.view(-1),
            )
            optimizer.zero_grad()
            loss.backward()
            optimizer.step()

            self._state.n_trained_conversations += 1
            logger.debug(
                "Twin fine-tuned on conversation %d, loss=%.4f",
                self._state.n_trained_conversations, loss.item(),
            )
        except Exception as e:
            logger.warning("Twin fine-tuning step failed: %s", e)
        finally:
            self.base_model.eval()

        # Save state.
        self._persist_state()
        return min(float(self._state.n_trained_conversations) / 1000.0, 1.0)

    # ─────────────────────────────────────────────────────────────────────────
    # Inference (Offline proxy)
    # ─────────────────────────────────────────────────────────────────────────

    def respond(self, caller_id: str, message: str) -> str:
        """
        Generate a response in the user's style.

        Must NEVER make commitments or reveal sensitive information
        (Requirement 6, AC 6).  Always identifies itself as a Digital Twin
        (Requirement 6, AC 7).

        Args:
            caller_id: ID of the peer sending the message.
            message:   Incoming text message.

        Returns:
            Response string with Digital Twin disclaimer prefix.
        """
        if not self._state or not self._state.is_active:
            return (
                TWIN_DISCLAIMER_PREFIX
                + "The user's Digital Twin is currently unavailable."
            )

        self.base_model.eval()
        max_seq_len = self.base_model.pos_emb.num_embeddings
        with torch.no_grad():
            # Tokenise message (simplified: use character byte values).
            # Reserve room for BOS, EOS, and up to 64 generated tokens.
            max_msg = max(1, max_seq_len - 2)
            msg_bytes = message.encode("utf-8")[:max_msg]
            tokens = [2] + list(msg_bytes) + [3]  # BOS/EOS framing
            input_ids = torch.tensor([tokens], dtype=torch.long).to(self.device)

            # Generate response tokens.
            output_ids = []
            for _ in range(64):
                # Sliding window: never feed more than max_seq_len tokens at once.
                ids_window = input_ids[:, -max_seq_len:]
                logits = self.base_model(ids_window)[:, -1, :]
                next_token = logits.argmax(dim=-1).item()
                if next_token == 3:  # EOS
                    break
                output_ids.append(next_token)
                input_ids = torch.cat(
                    [input_ids, torch.tensor([[next_token]], device=self.device)],
                    dim=1,
                )

        # Decode output tokens to text.
        try:
            raw_response = bytes([t % 256 for t in output_ids]).decode(
                "utf-8", errors="replace"
            )
        except Exception:
            raw_response = "I'm not sure how to respond right now."

        # Safety filter: block forbidden outputs.
        response_lower = raw_response.lower()
        for phrase in FORBIDDEN_OUTPUTS:
            if phrase in response_lower:
                raw_response = (
                    "I can't discuss that right now. "
                    "Please reach out to the user directly."
                )
                break

        response = TWIN_DISCLAIMER_PREFIX + raw_response

        # Record interaction.
        if self._state and self._is_offline:
            self._state.offline_interactions.append(
                TwinInteraction(
                    timestamp=time.time(),
                    caller_id=caller_id,
                    incoming_message=message,
                    twin_response=response,
                )
            )
            self._persist_state()

        return response

    # ─────────────────────────────────────────────────────────────────────────
    # Offline summary (Requirement 6, AC 5)
    # ─────────────────────────────────────────────────────────────────────────

    def get_offline_summary(self, since: float = 0.0) -> tuple[str, int]:
        """
        Return a summary of interactions that occurred while offline.

        Args:
            since: Unix timestamp; only interactions after this are included.

        Returns:
            (summary_text, interaction_count) tuple.
        """
        if not self._state:
            return "No Digital Twin state available.", 0

        interactions = [
            i for i in self._state.offline_interactions
            if i.timestamp >= since
        ]
        count = len(interactions)

        if count == 0:
            return "No interactions occurred while you were offline.", 0

        summary_lines = [
            f"While you were offline, your Digital Twin handled {count} "
            f"interaction(s):"
        ]
        for i, interaction in enumerate(interactions[:10], start=1):
            ts = time.strftime("%H:%M:%S", time.localtime(interaction.timestamp))
            summary_lines.append(
                f"  {i}. [{ts}] {interaction.caller_id}: {interaction.incoming_message[:50]}"
            )
        if count > 10:
            summary_lines.append(f"  ... and {count - 10} more.")

        return "\n".join(summary_lines), count

    # ─────────────────────────────────────────────────────────────────────────
    # Persistence
    # ─────────────────────────────────────────────────────────────────────────

    def _persist_state(self) -> None:
        """Save the current Twin state to disk."""
        if not self.state_path or not self._state:
            return
        try:
            data = asdict(self._state)
            self.state_path.write_text(
                json.dumps(data, indent=2), encoding="utf-8"
            )
        except Exception as e:
            logger.warning("Failed to persist Digital Twin state: %s", e)
