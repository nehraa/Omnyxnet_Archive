# quest_engine.py — Dream Map Progressive Combat and Questing Engine
#
# Implements Requirement 11: Progressive Combat and Questing.
#
# Architecture:
#   QuestEngine generates context-aware quest goals based on conversation topics,
#   tracks progress across the Dream Map, resolves battle outcomes from debate/
#   logic interactions, and awards cosmetic rewards.
#
#   The engine is driven by the Emotion Analyzer's output vectors and message
#   content (fed from the IPC layer).
#
# Key concepts:
#   Quest     — A single objective (e.g., "Explore the Forest zone together")
#   Battle    — A debate or logic puzzle resolved by both participants
#   Progress  — Position on the Dream Map, represented as (x, y) in [-1, 1]²
#   Reward    — Cosmetic avatar item awarded for quest/battle completion
#
# All state is held in RAM (no persistent storage — Ghost Protocol Req 1).

from __future__ import annotations

import json
import time
import random
import hashlib
import hmac
from dataclasses import dataclass, field, asdict
from enum import Enum
from typing import List, Optional, Dict, Any


# ── Enums ─────────────────────────────────────────────────────────────────────

class QuestType(str, Enum):
    EXPLORATION   = "exploration"    # Move to a new Dream Map biome
    DEBATE        = "debate"         # Win a logic debate → Battle victory
    COLLABORATIVE = "collaborative"  # Reach consensus on a topic
    CREATIVE      = "creative"       # Tell a collaborative story
    FLOW_SYNC     = "flow_sync"      # Achieve physiological sync


class QuestStatus(str, Enum):
    ACTIVE    = "active"
    COMPLETED = "completed"
    FAILED    = "failed"
    PENDING   = "pending"


class RewardType(str, Enum):
    AVATAR_ITEM    = "avatar_item"
    MAP_UNLOCK     = "map_unlock"
    NEBULA_EFFECT  = "nebula_effect"
    RELIC_PATTERN  = "relic_pattern"


# ── Data classes ──────────────────────────────────────────────────────────────

@dataclass
class Quest:
    """A single quest objective on the Dream Map."""
    id: str
    quest_type: QuestType
    title: str
    description: str
    status: QuestStatus = QuestStatus.ACTIVE
    progress: float = 0.0        # 0.0 (start) → 1.0 (complete)
    target_biome: Optional[str] = None
    target_topic: Optional[str] = None
    reward: Optional["Reward"] = None
    created_at: float = field(default_factory=time.time)
    completed_at: Optional[float] = None
    # Mutual agreement required to advance (Requirement 11.7)
    requires_mutual: bool = True
    participant_progress: Dict[str, float] = field(default_factory=dict)

    def to_dict(self) -> Dict[str, Any]:
        d = asdict(self)
        d["quest_type"] = self.quest_type.value
        d["status"] = self.status.value
        if self.reward:
            d["reward"] = self.reward.to_dict()
        return d


@dataclass
class Battle:
    """A debate or logic puzzle between two participants."""
    id: str
    topic: str
    challenger_id: str
    defender_id: str
    started_at: float = field(default_factory=time.time)
    completed: bool = False
    winner_id: Optional[str] = None
    # Argument quality scores per participant, updated by BitNet analysis
    scores: Dict[str, float] = field(default_factory=dict)
    # Number of exchange turns so far
    turn_count: int = 0
    # Minimum turns before a winner can be declared
    min_turns: int = 4

    def to_dict(self) -> Dict[str, Any]:
        return asdict(self)


@dataclass
class Reward:
    """Cosmetic reward earned by completing a quest or battle."""
    reward_id: str
    reward_type: RewardType
    name: str
    description: str
    cryptographic_proof: str  # HMAC-SHA256 of (reward_id + participant_ids)
    earned_at: float = field(default_factory=time.time)

    def to_dict(self) -> Dict[str, Any]:
        d = asdict(self)
        d["reward_type"] = self.reward_type.value
        return d


@dataclass
class DreamMapPosition:
    """A participant's current position on the Dream Map."""
    participant_id: str
    x: float = 0.0   # [-1, 1]  horizontal position
    y: float = 0.0   # [-1, 1]  vertical position
    # Current biome derived from (x, y)
    biome: str = "neutral"
    last_updated: float = field(default_factory=time.time)

    @property
    def region_key(self) -> str:
        """Map (x, y) to a named region for quest targeting."""
        if self.y > 0.5:
            return "celestial" if self.x > 0 else "forest"
        elif self.y < -0.5:
            return "volcanic" if self.x > 0 else "wasteland"
        else:
            return "neutral"

    def move_toward(self, target_x: float, target_y: float, step: float = 0.1) -> None:
        """Move toward a target position by step amount."""
        dx = target_x - self.x
        dy = target_y - self.y
        dist = (dx * dx + dy * dy) ** 0.5
        if dist > 0:
            self.x += (dx / dist) * min(step, dist)
            self.y += (dy / dist) * min(step, dist)
        self.biome = self.region_key
        self.last_updated = time.time()


# ── Quest templates ───────────────────────────────────────────────────────────

_AFFIRMATIVE_WORDS = frozenset({
    "yes", "agree", "agreed", "exactly", "right", "true",
    "definitely", "absolutely", "correct", "precisely", "sure",
    "indeed", "affirmative", "yep", "yup",
})

_QUEST_TEMPLATES = [
    {
        "quest_type": QuestType.EXPLORATION,
        "title": "Journey to the Celestial Plains",
        "description": "Have a positive, uplifting conversation to move your Dream Map to the Celestial biome.",
        "target_biome": "celestial",
        "reward_type": RewardType.MAP_UNLOCK,
        "reward_name": "Celestial Passport",
    },
    {
        "quest_type": QuestType.DEBATE,
        "title": "The Great Debate",
        "description": "Engage in a structured debate. Make at least 4 well-argued points to win the Battle.",
        "target_biome": None,
        "reward_type": RewardType.AVATAR_ITEM,
        "reward_name": "Debate Champion's Crown",
    },
    {
        "quest_type": QuestType.COLLABORATIVE,
        "title": "Common Ground",
        "description": "Find 3 topics you both agree on to build the Forest biome together.",
        "target_biome": "forest",
        "reward_type": RewardType.NEBULA_EFFECT,
        "reward_name": "Forest Aura",
    },
    {
        "quest_type": QuestType.CREATIVE,
        "title": "Story Weavers",
        "description": "Tell a collaborative story with at least 6 exchanges, each building on the last.",
        "target_biome": "forest",
        "reward_type": RewardType.RELIC_PATTERN,
        "reward_name": "Story Weaver's Glyph",
    },
    {
        "quest_type": QuestType.FLOW_SYNC,
        "title": "Heartbeat Resonance",
        "description": "Achieve physiological sync (Flow State) while in an active conversation.",
        "target_biome": "celestial",
        "reward_type": RewardType.AVATAR_ITEM,
        "reward_name": "Sync Crystal",
    },
    {
        "quest_type": QuestType.EXPLORATION,
        "title": "Face the Volcanic Depths",
        "description": "Have a difficult but honest conversation to unlock the Volcanic biome's hidden boss.",
        "target_biome": "volcanic",
        "reward_type": RewardType.MAP_UNLOCK,
        "reward_name": "Volcanic Rune",
    },
]


# ── QuestEngine ───────────────────────────────────────────────────────────────

class QuestEngine:
    """
    Manages quest lifecycle, battle resolution, and Dream Map progression.

    One QuestEngine instance is created per active Dimension (conversation session).
    All state is in RAM; the Ghost Protocol ensures no persistence.
    """

    def __init__(
        self,
        dimension_id: str,
        participant_ids: List[str],
        signing_key: bytes,
        gamification_enabled: bool = True,
    ) -> None:
        self.dimension_id = dimension_id
        self.participant_ids = participant_ids
        self._signing_key = signing_key
        self.gamification_enabled = gamification_enabled

        # Per-dimension state (all RAM-only).
        self.active_quest: Optional[Quest] = None
        self.completed_quests: List[Quest] = []
        self.active_battle: Optional[Battle] = None
        self.completed_battles: List[Battle] = []
        self.rewards: List[Reward] = []
        self.positions: Dict[str, DreamMapPosition] = {
            pid: DreamMapPosition(participant_id=pid)
            for pid in participant_ids
        }
        # Message + exchange counters for progress tracking.
        self._message_count: int = 0
        self._agreement_count: int = 0
        self._story_turn_count: int = 0

        # Generate the first quest immediately.
        if self.gamification_enabled:
            self.active_quest = self._generate_quest()

    # ── Public API ────────────────────────────────────────────────────────────

    def on_message(
        self,
        sender_id: str,
        message_text: str,
        emotion_vector: List[float],
        sentiment: float,
    ) -> Dict[str, Any]:
        """
        Process a new message and return any quest/battle events that occurred.

        Returns a dict with:
          - "quest_event": None | Quest.to_dict() when quest advances
          - "battle_event": None | Battle.to_dict() when battle advances
          - "position_update": dict of participant_id → position
          - "reward": None | Reward.to_dict() when reward earned
          - "boss_spawn": bool — True when Flow State unlocks a hidden boss
        """
        if not self.gamification_enabled:
            return {"quest_event": None, "battle_event": None,
                    "position_update": {}, "reward": None, "boss_spawn": False}

        self._message_count += 1
        result: Dict[str, Any] = {
            "quest_event": None,
            "battle_event": None,
            "position_update": {},
            "reward": None,
            "boss_spawn": False,
        }

        # ── Update Dream Map position based on sentiment ───────────────────────
        pos = self.positions.get(sender_id)
        if pos:
            target_x = sentiment                      # x correlates to sentiment
            target_y = self._emotion_to_y(emotion_vector)
            pos.move_toward(target_x, target_y, step=0.08)
            result["position_update"][sender_id] = {
                "x": pos.x,
                "y": pos.y,
                "biome": pos.biome,
            }

        # ── Quest progress ────────────────────────────────────────────────────
        if self.active_quest:
            quest_event = self._tick_quest(sender_id, message_text, emotion_vector, sentiment)
            if quest_event:
                result["quest_event"] = quest_event

        # ── Active battle progress ─────────────────────────────────────────────
        if self.active_battle and not self.active_battle.completed:
            battle_event = self._tick_battle(sender_id, message_text, emotion_vector)
            if battle_event:
                result["battle_event"] = battle_event

        return result

    def initiate_battle(self, challenger_id: str) -> Optional[Dict[str, Any]]:
        """
        Start a new Battle (debate challenge).
        Returns the Battle dict or None if a battle is already active.
        """
        if not self.gamification_enabled:
            return None
        if self.active_battle and not self.active_battle.completed:
            return None  # battle already in progress
        defender_id = next(
            (pid for pid in self.participant_ids if pid != challenger_id),
            challenger_id
        )
        battle_id = self._make_id(f"battle:{self.dimension_id}:{time.time()}")
        self.active_battle = Battle(
            id=battle_id,
            topic=self._guess_debate_topic(),
            challenger_id=challenger_id,
            defender_id=defender_id,
        )
        return self.active_battle.to_dict()

    def on_flow_state(self, sync_level: float) -> Dict[str, Any]:
        """
        Triggered when physiological sync is detected (Requirement 13.3/13.4).
        - Updates Dream Map with Flow State event.
        - Potentially spawns hidden boss if sync_level is very high.
        """
        if not self.gamification_enabled:
            return {}

        boss_spawn = sync_level >= 0.90
        # Move all participants toward the Celestial zone.
        for pos in self.positions.values():
            pos.move_toward(0.5, 0.8, step=0.2)

        # Complete the Flow Sync quest if active.
        quest_event = None
        if (
            self.active_quest
            and self.active_quest.quest_type == QuestType.FLOW_SYNC
            and self.active_quest.status == QuestStatus.ACTIVE
        ):
            quest_event = self._complete_quest(self.active_quest)

        return {
            "boss_spawn": boss_spawn,
            "quest_event": quest_event,
            "position_update": {
                pid: {"x": p.x, "y": p.y, "biome": p.biome}
                for pid, p in self.positions.items()
            },
        }

    def get_state(self) -> Dict[str, Any]:
        """Return the full quest/battle/position state for synchronisation."""
        return {
            "dimension_id": self.dimension_id,
            "active_quest": self.active_quest.to_dict() if self.active_quest else None,
            "completed_quests": [q.to_dict() for q in self.completed_quests],
            "active_battle": self.active_battle.to_dict() if self.active_battle else None,
            "rewards": [r.to_dict() for r in self.rewards],
            "positions": {
                pid: {"x": p.x, "y": p.y, "biome": p.biome}
                for pid, p in self.positions.items()
            },
        }

    # ── Private helpers ───────────────────────────────────────────────────────

    def _generate_quest(self) -> Quest:
        """Choose the next appropriate quest based on current state."""
        # Avoid repeating the same quest type consecutively.
        used_types = {q.quest_type for q in self.completed_quests[-2:]}
        templates = [t for t in _QUEST_TEMPLATES if t["quest_type"] not in used_types]
        if not templates:
            templates = _QUEST_TEMPLATES
        template = random.choice(templates)

        reward = self._make_reward(
            template["reward_type"],
            template["reward_name"],
        )
        quest_id = self._make_id(f"quest:{self.dimension_id}:{len(self.completed_quests)}")
        return Quest(
            id=quest_id,
            quest_type=template["quest_type"],
            title=template["title"],
            description=template["description"],
            target_biome=template.get("target_biome"),
            reward=reward,
            participant_progress={pid: 0.0 for pid in self.participant_ids},
        )

    def _tick_quest(
        self,
        sender_id: str,
        message_text: str,
        emotion_vector: List[float],
        sentiment: float,
    ) -> Optional[Dict[str, Any]]:
        """Advance active quest progress and return an event dict if quest completes."""
        quest = self.active_quest
        if not quest or quest.status != QuestStatus.ACTIVE:
            return None

        completed = False

        if quest.quest_type == QuestType.EXPLORATION:
            # Check whether both participants have reached the target biome.
            if quest.target_biome:
                in_biome = sum(
                    1 for p in self.positions.values()
                    if p.biome == quest.target_biome
                )
                quest.progress = in_biome / len(self.positions)
                if quest.progress >= 1.0:
                    completed = True

        elif quest.quest_type == QuestType.COLLABORATIVE:
            # Count agreement signals (positive sentiment + short affirmative words).
            if sentiment > 0.3 and any(w in message_text.lower().split() for w in _AFFIRMATIVE_WORDS):
                self._agreement_count += 1
            quest.progress = min(self._agreement_count / 3.0, 1.0)
            if quest.progress >= 1.0:
                completed = True

        elif quest.quest_type == QuestType.CREATIVE:
            # Count story exchange turns (short heuristic: ≥ 10 words = story contribution).
            if len(message_text.split()) >= 10:
                self._story_turn_count += 1
            quest.progress = min(self._story_turn_count / 6.0, 1.0)
            if quest.progress >= 1.0:
                completed = True

        elif quest.quest_type == QuestType.FLOW_SYNC:
            # Completed externally via on_flow_state().
            pass

        elif quest.quest_type == QuestType.DEBATE:
            # Quest completes when the battle completes.
            if self.active_battle and self.active_battle.completed:
                completed = True

        if completed:
            return self._complete_quest(quest)
        return None

    def _complete_quest(self, quest: Quest) -> Dict[str, Any]:
        quest.status = QuestStatus.COMPLETED
        quest.progress = 1.0
        quest.completed_at = time.time()
        self.completed_quests.append(quest)
        self.active_quest = None

        event = {"type": "quest_completed", "quest": quest.to_dict()}

        if quest.reward:
            self.rewards.append(quest.reward)
            event["reward"] = quest.reward.to_dict()

        # Generate the next quest automatically (Requirement 11.1).
        self.active_quest = self._generate_quest()
        event["next_quest"] = self.active_quest.to_dict()
        return event

    def _tick_battle(
        self,
        sender_id: str,
        message_text: str,
        emotion_vector: List[float],
    ) -> Optional[Dict[str, Any]]:
        """Update battle scores and resolve winner if enough turns have passed."""
        battle = self.active_battle
        if not battle:
            return None

        # Score the argument: length + emotional engagement + lexical diversity.
        words = message_text.split()
        lexical_diversity = len(set(words)) / max(len(words), 1)
        emotion_engagement = sum(abs(e) for e in emotion_vector[:4]) / 4.0
        score = (
            min(len(words) / 50.0, 1.0) * 0.4 +
            emotion_engagement * 0.4 +
            lexical_diversity * 0.2
        )
        battle.scores[sender_id] = battle.scores.get(sender_id, 0.0) + score
        battle.turn_count += 1

        # Resolve once minimum turns have been completed.
        if battle.turn_count >= battle.min_turns:
            winner_id = max(battle.scores, key=battle.scores.get)
            battle.winner_id = winner_id
            battle.completed = True
            self.completed_battles.append(battle)

            # Award winner.
            winner_reward = self._make_reward(
                RewardType.AVATAR_ITEM,
                "Debate Champion's Laurels",
            )
            self.rewards.append(winner_reward)
            return {
                "type": "battle_completed",
                "battle": battle.to_dict(),
                "winner_id": winner_id,
                "reward": winner_reward.to_dict(),
            }
        return None

    def _make_reward(self, reward_type: RewardType, name: str) -> Reward:
        reward_id = self._make_id(f"reward:{name}:{time.time()}")
        proof = hmac.new(
            self._signing_key,
            f"{reward_id}:{'|'.join(sorted(self.participant_ids))}".encode(),
            hashlib.sha256,
        ).hexdigest()
        return Reward(
            reward_id=reward_id,
            reward_type=reward_type,
            name=name,
            description=f"Earned in Dimension {self.dimension_id[:8]}…",
            cryptographic_proof=proof,
        )

    @staticmethod
    def _make_id(seed: str) -> str:
        return hashlib.sha256(seed.encode()).hexdigest()[:16]

    @staticmethod
    def _emotion_to_y(emotion_vector: List[float]) -> float:
        """Map emotion vector to a y-coordinate on the Dream Map."""
        if not emotion_vector:
            return 0.0
        # Use first 4 dimensions: joy, sadness, anger, surprise.
        joy      = emotion_vector[0] if len(emotion_vector) > 0 else 0.0
        sadness  = emotion_vector[1] if len(emotion_vector) > 1 else 0.0
        anger    = emotion_vector[2] if len(emotion_vector) > 2 else 0.0
        surprise = emotion_vector[3] if len(emotion_vector) > 3 else 0.0
        # Joy + surprise push up; sadness + anger push down.
        return max(-1.0, min(1.0, (joy + surprise) - (sadness + anger)))

    def _guess_debate_topic(self) -> str:
        topics = [
            "technology and privacy",
            "art versus science",
            "the nature of consciousness",
            "optimism versus pragmatism",
            "the value of tradition",
        ]
        return random.choice(topics)


# ── Unit tests ────────────────────────────────────────────────────────────────

def _run_tests() -> None:
    import os
    key = os.urandom(32)
    engine = QuestEngine(
        dimension_id="test-dim-001",
        participant_ids=["alice", "bob"],
        signing_key=key,
    )

    assert engine.active_quest is not None, "Quest should be generated at init"
    assert engine.gamification_enabled

    # Simulate messages with positive sentiment → should push toward celestial.
    emotion_vec = [0.8, 0.1, 0.0, 0.3, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0]
    for _ in range(10):
        result = engine.on_message("alice", "Yes, I completely agree with that idea!", emotion_vec, 0.8)
    assert "position_update" in result
    assert "alice" in result["position_update"]

    # Simulate flow state.
    flow_result = engine.on_flow_state(0.95)
    assert flow_result.get("boss_spawn") is True

    # Simulate battle.
    battle = engine.initiate_battle("alice")
    assert battle is not None
    assert engine.active_battle is not None

    for i in range(5):
        engine.on_message(
            "alice" if i % 2 == 0 else "bob",
            "I strongly disagree with that position because the evidence clearly shows " +
            "that the fundamental assumptions are flawed and we should reconsider.",
            emotion_vec,
            0.2,
        )
    # Battle should be completed after 5 turns (min_turns=4).
    assert engine.active_battle is not None
    assert engine.active_battle.completed

    state = engine.get_state()
    assert "active_quest" in state
    assert "rewards" in state
    assert len(engine.rewards) > 0

    print("QuestEngine: all tests passed.")


if __name__ == "__main__":
    _run_tests()
