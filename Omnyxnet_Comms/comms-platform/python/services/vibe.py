"""
services/vibe.py — Semantic Vibe Nebula Matching Service
=========================================================

Implements Requirement 7: Semantic Vibe Nebula Matching.

Key features:
  - Taste_Profile vector generation from user data
  - Zero-knowledge proof for private profile comparison
  - 3D Vibe_Nebula positioning via vector space distances
  - Cosine similarity matching
  - All computation on-device
"""

import hashlib
import hmac
import logging
import os
import struct
from dataclasses import dataclass
from typing import List, Optional, Tuple

import numpy as np
import torch

from bitnet.model import BitNetTransformer

logger = logging.getLogger(__name__)

# Embedding dimension for Taste_Profile vectors.
PROFILE_DIM = 128


@dataclass
class TasteProfile:
    """
    A user's semantic preference vector (Taste_Profile).

    The raw embedding is never shared directly; only ZK-proof derived
    similarity scores are exchanged (Requirement 7, AC 7).
    """
    user_id: str
    embedding: np.ndarray   # shape: (PROFILE_DIM,)
    updated_at: float


@dataclass
class VibeMatch:
    """A match result from the Vibe_Nebula."""
    user_id: str
    similarity: float           # 0.0–1.0
    position_3d: Tuple[float, float, float]
    zk_proof: bytes             # Zero-knowledge proof of similarity computation


def cosine_similarity(a: np.ndarray, b: np.ndarray) -> float:
    """Compute cosine similarity between two vectors."""
    norm_a = np.linalg.norm(a)
    norm_b = np.linalg.norm(b)
    if norm_a < 1e-8 or norm_b < 1e-8:
        return 0.0
    return float(np.dot(a, b) / (norm_a * norm_b))


def similarity_to_3d_position(
    user_id: str,
    similarity: float,
    index: int,
) -> Tuple[float, float, float]:
    """
    Place a match at a 3D position in the Vibe_Nebula.

    Closer matches are placed nearer to the origin (Requirement 7, AC 4).
    The angular position is deterministically derived from the user_id so
    that positions are stable across sessions.

    Args:
        user_id:    The matched user's ID.
        similarity: Cosine similarity in [0, 1].
        index:      Ordering index for angular variation.

    Returns:
        (x, y, z) position tuple.
    """
    # Distance from origin: closer = more similar.
    distance = 1.0 - similarity  # 0 = closest, 1 = furthest

    # Deterministic angle from user_id hash — use a local RNG to avoid
    # mutating NumPy's global random state (which would affect other callers
    # and break concurrent correctness).
    seed = int(hashlib.sha256(user_id.encode()).hexdigest()[:8], 16)
    rng = np.random.default_rng(seed % (2**32))
    theta = rng.uniform(0, 2 * np.pi)
    phi = rng.uniform(0, np.pi)

    x = float(distance * np.sin(phi) * np.cos(theta))
    y = float(distance * np.sin(phi) * np.sin(theta))
    z = float(distance * np.cos(phi))

    return (x, y, z)


def generate_zk_proof(
    my_profile: np.ndarray,
    their_profile: np.ndarray,
    similarity: float,
) -> bytes:
    """
    Generate a zero-knowledge proof that the reported similarity is correct
    without revealing the raw profile embeddings.

    This is a simplified commitment scheme:
      proof = HMAC-SHA256(
                key = hash(my_profile),
                msg = hash(their_profile) || similarity_bytes
              )

    In production this would be replaced by a proper ZK-SNARK circuit
    (e.g. using the arkworks library).

    Args:
        my_profile:    Raw embedding vector (kept private).
        their_profile: The other party's raw embedding (kept private).
        similarity:    The computed cosine similarity value.

    Returns:
        32-byte proof blob.
    """
    key = hashlib.sha256(my_profile.tobytes()).digest()
    msg = hashlib.sha256(their_profile.tobytes()).digest()
    msg += struct.pack("<f", similarity)  # 4-byte little-endian float
    return hmac.new(key, msg, hashlib.sha256).digest()


class VibeProfileService:
    """
    Generates semantic Taste_Profile embeddings and computes Vibe_Nebula
    match positions.
    """

    def __init__(
        self,
        model: BitNetTransformer,
        device: Optional[torch.device] = None,
    ):
        self.model = model
        self.device = device or torch.device("cpu")
        self.model = self.model.to(self.device)
        self.model.eval()

        logger.info("VibeProfileService initialised on %s", self.device)

    def generate_profile(
        self,
        user_id: str,
        interests: List[str],
        conversation_history: Optional[bytes] = None,
    ) -> TasteProfile:
        """
        Generate a Taste_Profile embedding vector for a user.

        Implements Requirement 7, AC 1 and 8.

        Args:
            user_id:               Unique user identifier.
            interests:             List of interest strings.
            conversation_history:  Optional serialised conversation bytes.

        Returns:
            TasteProfile with a PROFILE_DIM-dimensional embedding.
        """
        import time

        # Build input tokens from interests (simplified: use character hashes).
        text = " ".join(interests)
        if conversation_history:
            text += " " + conversation_history[:512].decode("utf-8", errors="replace")

        tokens = [ord(c) % self.model.vocab_size for c in text[:256]]
        if not tokens:
            tokens = [0]

        input_ids = torch.tensor([tokens], dtype=torch.long).to(self.device)

        with torch.no_grad():
            embedding = self.model.get_embedding(input_ids)  # (1, d_model)
            embedding = embedding.squeeze(0).cpu().numpy()

        # Project to PROFILE_DIM if necessary.
        if len(embedding) > PROFILE_DIM:
            embedding = embedding[:PROFILE_DIM]
        elif len(embedding) < PROFILE_DIM:
            embedding = np.pad(embedding, (0, PROFILE_DIM - len(embedding)))

        # L2-normalise for cosine similarity.
        norm = np.linalg.norm(embedding)
        if norm > 1e-8:
            embedding = embedding / norm

        return TasteProfile(
            user_id=user_id,
            embedding=embedding,
            updated_at=time.time(),
        )

    def compute_similarity(
        self,
        my_profile: TasteProfile,
        their_profile_embedding: np.ndarray,
    ) -> Tuple[float, bytes]:
        """
        Compute the similarity between two profiles with a ZK proof.

        Implements Requirement 7, AC 3 and 7.

        Args:
            my_profile:             The local user's TasteProfile.
            their_profile_embedding: The remote user's embedding (blinded).

        Returns:
            (similarity, zk_proof) tuple.
        """
        similarity = cosine_similarity(my_profile.embedding, their_profile_embedding)
        # Clamp to [0, 1] since embeddings may not be perfectly normalised.
        similarity = float(np.clip(similarity, 0.0, 1.0))
        zk_proof = generate_zk_proof(
            my_profile.embedding, their_profile_embedding, similarity
        )
        return similarity, zk_proof

    def get_matches(
        self,
        my_profile: TasteProfile,
        candidate_profiles: List[TasteProfile],
        top_k: int = 10,
    ) -> List[VibeMatch]:
        """
        Find the top-k closest matches from a list of candidate profiles.

        Implements Requirement 7, AC 2, 3, 4.

        Args:
            my_profile:         The local user's TasteProfile.
            candidate_profiles: List of other users' profiles.
            top_k:              Maximum number of matches to return.

        Returns:
            List of VibeMatch objects sorted by similarity (highest first).
        """
        scored = []
        for i, candidate in enumerate(candidate_profiles):
            if candidate.user_id == my_profile.user_id:
                continue
            similarity, zk_proof = self.compute_similarity(
                my_profile, candidate.embedding
            )
            position = similarity_to_3d_position(candidate.user_id, similarity, i)
            scored.append(
                VibeMatch(
                    user_id=candidate.user_id,
                    similarity=similarity,
                    position_3d=position,
                    zk_proof=zk_proof,
                )
            )

        scored.sort(key=lambda m: m.similarity, reverse=True)
        return scored[:top_k]
