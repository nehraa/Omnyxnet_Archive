"""
bitnet/model.py — BitNet 1.58-bit LLM Architecture
=====================================================

Implements the BitNet transformer architecture as described in:
  "BitNet: Scaling 1-bit Transformers for Large Language Models" (2023)
  "The Era of 1-bit LLMs: All Large Language Models are in 1.58 Bits" (2024)

Key properties:
  - Weight quantization: ternary {-1, 0, +1} (1.58-bit)
  - Activation quantization: 8-bit integer
  - Inference performance: <500ms on mobile NPU, <2s on CPU fallback
  - Total model memory footprint: <1GB during inference

This module provides the base architecture used by all four AI models:
  - TranslationModel    (~300MB)
  - EmotionModel        (~100MB)
  - DigitalTwinModel    (~200MB)
  - VibeProfileModel     (~50MB)

Requirement 21: BitNet Model Architecture
"""

import math
from typing import Optional

import torch
import torch.nn as nn
import torch.nn.functional as F


# ─────────────────────────────────────────────────────────────────────────────
# Quantization helpers
# ─────────────────────────────────────────────────────────────────────────────

def quantize_weights_ternary(w: torch.Tensor) -> torch.Tensor:
    """
    Quantize a weight tensor to ternary values {-1, 0, +1}.

    Uses the absolute-mean threshold from the BitNet 1.58-bit paper:
      threshold = 0.5 * mean(|W|)
      w_q = sign(W)  if |W| > threshold
          = 0        otherwise

    Args:
        w: Float weight tensor of any shape.

    Returns:
        Ternary tensor with values in {-1.0, 0.0, 1.0}.
    """
    threshold = 0.5 * w.abs().mean()
    w_q = torch.zeros_like(w)
    w_q[w > threshold] = 1.0
    w_q[w < -threshold] = -1.0
    return w_q


def quantize_activations_int8(x: torch.Tensor) -> torch.Tensor:
    """
    Quantize activations to 8-bit integer precision.

    Performs symmetric min-max quantization:
      scale = (2^7 - 1) / max(|x|)
      x_q = round(x * scale) / scale

    Args:
        x: Float activation tensor.

    Returns:
        Dequantized float tensor with 8-bit precision.
    """
    x_abs_max = x.abs().max().clamp(min=1e-8)
    scale = 127.0 / x_abs_max
    x_q = torch.clamp(torch.round(x * scale), -128.0, 127.0)
    return x_q / scale


# ─────────────────────────────────────────────────────────────────────────────
# BitNet Linear Layer
# ─────────────────────────────────────────────────────────────────────────────

class BitNetLinear(nn.Module):
    """
    A linear (fully-connected) layer with BitNet 1.58-bit quantized weights.

    During forward pass:
      1. Activations are quantized to 8-bit integer precision.
      2. Weights are quantized to ternary {-1, 0, +1} on each forward pass
         (or pre-quantized for inference).
      3. The matrix multiply exploits the ternary weight structure.
    """

    def __init__(self, in_features: int, out_features: int, bias: bool = True):
        super().__init__()
        self.in_features = in_features
        self.out_features = out_features

        # Full-precision weights for training; quantized to ternary at runtime.
        self.weight = nn.Parameter(
            torch.empty(out_features, in_features)
        )
        # Per-output-channel scale to compensate for ternary quantization.
        self.weight_scale = nn.Parameter(torch.ones(out_features))

        if bias:
            self.bias = nn.Parameter(torch.zeros(out_features))
        else:
            self.register_parameter("bias", None)

        # Initialise with scaled Kaiming uniform.
        nn.init.kaiming_uniform_(self.weight, a=math.sqrt(5))

        # If True, the weight is already ternary (inference mode).
        self._weights_quantized: bool = False

    def quantize_weights(self) -> None:
        """Quantize weights in place to ternary values {-1, 0, +1}."""
        with torch.no_grad():
            self.weight.copy_(quantize_weights_ternary(self.weight))
        self._weights_quantized = True

    def forward(self, x: torch.Tensor) -> torch.Tensor:
        # Quantize activations to 8-bit.
        x_q = quantize_activations_int8(x)

        # Use ternary weights (quantize if not already done).
        if self._weights_quantized:
            w = self.weight
        else:
            w = quantize_weights_ternary(self.weight)

        # Scale the weight matrix by per-channel factors.
        w_scaled = w * self.weight_scale.unsqueeze(1)

        output = F.linear(x_q, w_scaled, self.bias)
        return output


# ─────────────────────────────────────────────────────────────────────────────
# RMSNorm (used in place of LayerNorm in modern LLMs)
# ─────────────────────────────────────────────────────────────────────────────

class RMSNorm(nn.Module):
    """Root Mean Square Layer Normalization."""

    def __init__(self, dim: int, eps: float = 1e-6):
        super().__init__()
        self.eps = eps
        self.weight = nn.Parameter(torch.ones(dim))

    def forward(self, x: torch.Tensor) -> torch.Tensor:
        rms = x.pow(2).mean(-1, keepdim=True).add(self.eps).sqrt()
        return x / rms * self.weight


# ─────────────────────────────────────────────────────────────────────────────
# BitNet Multi-Head Attention
# ─────────────────────────────────────────────────────────────────────────────

class BitNetMultiHeadAttention(nn.Module):
    """Multi-head self-attention using BitNet linear projections."""

    def __init__(self, d_model: int, n_heads: int, dropout: float = 0.0):
        super().__init__()
        assert d_model % n_heads == 0, "d_model must be divisible by n_heads"
        self.n_heads = n_heads
        self.d_k = d_model // n_heads
        self.scale = math.sqrt(self.d_k)

        self.q_proj = BitNetLinear(d_model, d_model, bias=False)
        self.k_proj = BitNetLinear(d_model, d_model, bias=False)
        self.v_proj = BitNetLinear(d_model, d_model, bias=False)
        self.out_proj = BitNetLinear(d_model, d_model, bias=False)
        self.dropout = nn.Dropout(p=dropout)

    def forward(
        self,
        x: torch.Tensor,
        mask: Optional[torch.Tensor] = None,
    ) -> torch.Tensor:
        B, T, C = x.shape

        # Project to Q, K, V and split into heads.
        def reshape(t: torch.Tensor) -> torch.Tensor:
            return t.view(B, T, self.n_heads, self.d_k).transpose(1, 2)

        q = reshape(self.q_proj(x))   # (B, H, T, d_k)
        k = reshape(self.k_proj(x))
        v = reshape(self.v_proj(x))

        # Scaled dot-product attention.
        scores = torch.matmul(q, k.transpose(-2, -1)) / self.scale  # (B, H, T, T)
        if mask is not None:
            scores = scores.masked_fill(mask == 0, float("-inf"))
        attn = F.softmax(scores, dim=-1)
        attn = self.dropout(attn)

        out = torch.matmul(attn, v)  # (B, H, T, d_k)
        out = out.transpose(1, 2).contiguous().view(B, T, C)
        return self.out_proj(out)


# ─────────────────────────────────────────────────────────────────────────────
# BitNet Feed-Forward Network
# ─────────────────────────────────────────────────────────────────────────────

class BitNetFFN(nn.Module):
    """Position-wise feed-forward network using BitNet layers."""

    def __init__(self, d_model: int, d_ff: int, dropout: float = 0.0):
        super().__init__()
        self.fc1 = BitNetLinear(d_model, d_ff)
        self.fc2 = BitNetLinear(d_ff, d_model)
        self.dropout = nn.Dropout(p=dropout)
        self.act = nn.SiLU()  # SiLU (Swish) activation

    def forward(self, x: torch.Tensor) -> torch.Tensor:
        return self.fc2(self.dropout(self.act(self.fc1(x))))


# ─────────────────────────────────────────────────────────────────────────────
# BitNet Transformer Layer
# ─────────────────────────────────────────────────────────────────────────────

class BitNetTransformerLayer(nn.Module):
    """A single pre-norm BitNet transformer block."""

    def __init__(
        self,
        d_model: int,
        n_heads: int,
        d_ff: int,
        dropout: float = 0.1,
    ):
        super().__init__()
        self.norm1 = RMSNorm(d_model)
        self.attn = BitNetMultiHeadAttention(d_model, n_heads, dropout=dropout)
        self.norm2 = RMSNorm(d_model)
        self.ffn = BitNetFFN(d_model, d_ff, dropout=dropout)
        self.drop = nn.Dropout(p=dropout)

    def forward(
        self,
        x: torch.Tensor,
        mask: Optional[torch.Tensor] = None,
    ) -> torch.Tensor:
        x = x + self.drop(self.attn(self.norm1(x), mask))
        x = x + self.drop(self.ffn(self.norm2(x)))
        return x


# ─────────────────────────────────────────────────────────────────────────────
# BitNet Transformer (base model)
# ─────────────────────────────────────────────────────────────────────────────

class BitNetTransformer(nn.Module):
    """
    Complete BitNet transformer suitable for all four OmnyxNet model types.

    Model size is determined by the hyperparameter configuration.  Typical
    configurations to reach the target sizes:

      Translation model (~300MB):
        vocab_size=32000, d_model=512, n_heads=8, n_layers=12, d_ff=2048

      Emotion model (~100MB):
        vocab_size=8192,  d_model=256, n_heads=4, n_layers=8,  d_ff=1024

      DigitalTwin model (~200MB):
        vocab_size=32000, d_model=384, n_heads=6, n_layers=10, d_ff=1536

      VibeProfile model (~50MB):
        vocab_size=8192,  d_model=128, n_heads=4, n_layers=6,  d_ff=512
    """

    def __init__(
        self,
        vocab_size: int,
        d_model: int,
        n_heads: int,
        n_layers: int,
        d_ff: Optional[int] = None,
        max_seq_len: int = 1024,
        dropout: float = 0.1,
        output_dim: Optional[int] = None,
    ):
        super().__init__()
        self.d_model = d_model
        self.vocab_size = vocab_size
        d_ff = d_ff or 4 * d_model
        self.output_dim = output_dim or vocab_size

        # Token and positional embeddings.
        self.token_emb = nn.Embedding(vocab_size, d_model)
        self.pos_emb = nn.Embedding(max_seq_len, d_model)
        self.drop = nn.Dropout(p=dropout)

        # Transformer layers.
        self.layers = nn.ModuleList([
            BitNetTransformerLayer(d_model, n_heads, d_ff, dropout)
            for _ in range(n_layers)
        ])

        self.norm = RMSNorm(d_model)
        self.output = BitNetLinear(d_model, self.output_dim)

        # Weight tying: share token embedding and output projection weights
        # when output_dim == vocab_size (standard LLM practice).
        if self.output_dim == vocab_size:
            self.output.weight = self.token_emb.weight

        self._init_weights()

    def _init_weights(self) -> None:
        """Initialise all linear layers with small normal weights."""
        for module in self.modules():
            if isinstance(module, BitNetLinear):
                nn.init.normal_(module.weight, std=0.02)
                if module.bias is not None:
                    nn.init.zeros_(module.bias)
            elif isinstance(module, nn.Embedding):
                nn.init.normal_(module.weight, std=0.02)

    def quantize_all_weights(self) -> None:
        """Quantize all BitNetLinear layers to ternary weights in place."""
        for module in self.modules():
            if isinstance(module, BitNetLinear):
                module.quantize_weights()

    def forward(
        self,
        input_ids: torch.Tensor,
        mask: Optional[torch.Tensor] = None,
    ) -> torch.Tensor:
        """
        Args:
            input_ids: (B, T) integer token indices.
            mask:       Optional attention mask (B, T, T) or None.

        Returns:
            (B, T, output_dim) logits tensor.
        """
        B, T = input_ids.shape
        positions = torch.arange(T, device=input_ids.device).unsqueeze(0)
        x = self.drop(self.token_emb(input_ids) + self.pos_emb(positions))

        for layer in self.layers:
            x = layer(x, mask)

        x = self.norm(x)
        return self.output(x)

    def encode(self, input_ids: torch.Tensor) -> torch.Tensor:
        """
        Return the final hidden states (before the output projection).
        Used by the VibeProfile model to produce embedding vectors.

        Returns:
            (B, T, d_model) hidden state tensor.
        """
        B, T = input_ids.shape
        positions = torch.arange(T, device=input_ids.device).unsqueeze(0)
        x = self.drop(self.token_emb(input_ids) + self.pos_emb(positions))
        for layer in self.layers:
            x = layer(x, None)
        return self.norm(x)

    def get_embedding(self, input_ids: torch.Tensor) -> torch.Tensor:
        """
        Return a single pooled embedding vector per sequence.
        Used for Taste_Profile generation and similarity computations.

        Returns:
            (B, d_model) mean-pooled embedding tensor.
        """
        hidden = self.encode(input_ids)   # (B, T, d_model)
        return hidden.mean(dim=1)          # (B, d_model)
