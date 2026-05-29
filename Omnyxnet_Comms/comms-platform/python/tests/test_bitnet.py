"""
tests/test_bitnet.py — Tests for the BitNet model architecture.

Requirement 21: BitNet Model Architecture
"""

import math
import sys
from pathlib import Path

import pytest
import torch

# Ensure project root is in path.
sys.path.insert(0, str(Path(__file__).parent.parent))

from bitnet.model import (
    BitNetLinear,
    BitNetTransformer,
    BitNetTransformerLayer,
    quantize_weights_ternary,
    quantize_activations_int8,
    RMSNorm,
)


class TestQuantization:
    def test_ternary_quantization_values(self):
        """All quantized weights must be in {-1, 0, +1}."""
        w = torch.randn(64, 64)
        w_q = quantize_weights_ternary(w)
        unique = set(w_q.unique().tolist())
        assert unique.issubset({-1.0, 0.0, 1.0}), \
            f"Unexpected ternary values: {unique}"

    def test_ternary_quantization_preserves_shape(self):
        w = torch.randn(32, 128)
        w_q = quantize_weights_ternary(w)
        assert w_q.shape == w.shape

    def test_int8_quantization_precision(self):
        """Int8 quantization should lose no more than 1/128 relative precision."""
        x = torch.randn(16, 32)
        x_q = quantize_activations_int8(x)
        # Max relative error should be bounded.
        max_abs = x.abs().max()
        if max_abs > 1e-6:
            rel_error = (x - x_q).abs().max() / max_abs
            assert rel_error < 0.02, f"Int8 relative error too large: {rel_error}"

    def test_int8_quantization_preserves_shape(self):
        x = torch.randn(8, 16, 64)
        x_q = quantize_activations_int8(x)
        assert x_q.shape == x.shape


class TestBitNetLinear:
    def test_forward_shape(self):
        layer = BitNetLinear(64, 128)
        x = torch.randn(2, 10, 64)
        out = layer(x)
        assert out.shape == (2, 10, 128)

    def test_quantize_weights_in_place(self):
        layer = BitNetLinear(32, 64)
        layer.quantize_weights()
        unique = set(layer.weight.data.unique().tolist())
        assert unique.issubset({-1.0, 0.0, 1.0})
        assert layer._weights_quantized

    def test_no_bias_option(self):
        layer = BitNetLinear(16, 32, bias=False)
        assert layer.bias is None

    def test_gradient_flows(self):
        """Gradients must flow through the layer during training."""
        layer = BitNetLinear(8, 16)
        x = torch.randn(2, 8, requires_grad=True)
        out = layer(x).sum()
        out.backward()
        assert x.grad is not None
        assert not torch.all(x.grad == 0)


class TestRMSNorm:
    def test_output_shape(self):
        norm = RMSNorm(64)
        x = torch.randn(2, 10, 64)
        out = norm(x)
        assert out.shape == x.shape

    def test_normalises_mean_to_approx_one(self):
        norm = RMSNorm(128)
        x = torch.randn(4, 16, 128) * 10  # Large scale
        out = norm(x)
        # After RMSNorm the RMS should be close to 1.
        rms = out.pow(2).mean(-1).sqrt()
        assert rms.mean().item() == pytest.approx(1.0, abs=0.5)


class TestBitNetTransformerLayer:
    def test_output_shape(self):
        layer = BitNetTransformerLayer(d_model=64, n_heads=4, d_ff=256)
        x = torch.randn(2, 8, 64)
        out = layer(x)
        assert out.shape == x.shape

    def test_residual_connection(self):
        """Output should not be identical to input (residual + transform)."""
        layer = BitNetTransformerLayer(d_model=32, n_heads=4, d_ff=128, dropout=0.0)
        layer.eval()
        x = torch.randn(1, 4, 32)
        out = layer(x)
        assert not torch.allclose(out, x)


class TestBitNetTransformer:
    @pytest.fixture
    def small_model(self):
        return BitNetTransformer(
            vocab_size=256,
            d_model=64,
            n_heads=4,
            n_layers=2,
            d_ff=256,
            max_seq_len=64,
            dropout=0.0,
        )

    def test_forward_output_shape(self, small_model):
        ids = torch.randint(0, 256, (2, 16))
        out = small_model(ids)
        assert out.shape == (2, 16, 256)

    def test_get_embedding_shape(self, small_model):
        ids = torch.randint(0, 256, (3, 8))
        emb = small_model.get_embedding(ids)
        assert emb.shape == (3, 64)  # (B, d_model)

    def test_encode_shape(self, small_model):
        ids = torch.randint(0, 256, (1, 12))
        hidden = small_model.encode(ids)
        assert hidden.shape == (1, 12, 64)

    def test_quantize_all_weights(self, small_model):
        small_model.quantize_all_weights()
        from bitnet.model import BitNetLinear
        for module in small_model.modules():
            if isinstance(module, BitNetLinear):
                assert module._weights_quantized

    def test_no_nan_in_output(self, small_model):
        small_model.eval()
        ids = torch.randint(0, 256, (2, 8))
        out = small_model(ids)
        assert not torch.isnan(out).any(), "NaN values in model output"
        assert not torch.isinf(out).any(), "Inf values in model output"


class TestBitNetTransformerSmoke:
    """Quick smoke tests for different model configurations."""

    @pytest.mark.parametrize("vocab_size,d_model,n_heads,n_layers", [
        (512, 32, 4, 2),
        (1024, 64, 4, 2),
        (8192, 128, 4, 4),
    ])
    def test_various_configs(self, vocab_size, d_model, n_heads, n_layers):
        model = BitNetTransformer(
            vocab_size=vocab_size,
            d_model=d_model,
            n_heads=n_heads,
            n_layers=n_layers,
        )
        model.eval()
        ids = torch.randint(0, vocab_size, (1, 8))
        out = model(ids)
        assert out.shape == (1, 8, vocab_size)
        assert not torch.isnan(out).any()
