"""
training/trainer.py — BitNet Quantization-Aware Training Pipeline
==================================================================

Implements Requirement 22: BitNet Model Training Pipeline.

Key features:
  - Quantization-aware training (QAT) with ternary weights
  - AdamW optimizer with cosine LR decay
  - Model export to TorchScript for mobile deployment
  - Cryptographic signing of trained models (SHA-256 checksum + optional HMAC-SHA256 sidecar)
  - NPU / CPU / GPU benchmark generation
"""

import hashlib
import hmac
import json
import logging
import os
import struct
import time
from dataclasses import dataclass, field, asdict
from pathlib import Path
from typing import Any, Dict, Iterator, List, Optional, Tuple

import torch
import torch.nn as nn
from torch.optim import AdamW
from torch.optim.lr_scheduler import CosineAnnealingLR

from bitnet.model import BitNetTransformer

logger = logging.getLogger(__name__)


# ─────────────────────────────────────────────────────────────────────────────
# Training Configuration
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class TrainingConfig:
    """All hyperparameters for a BitNet training run."""
    # Dataset
    train_data_path: str = ""
    val_data_path: str = ""
    # Architecture
    vocab_size: int = 32_000
    d_model: int = 512
    n_heads: int = 8
    n_layers: int = 12
    d_ff: int = 2048
    max_seq_len: int = 512
    dropout: float = 0.1
    # Training
    batch_size: int = 32
    epochs: int = 10
    learning_rate: float = 1e-4
    weight_decay: float = 0.01
    warmup_steps: int = 1000
    grad_clip: float = 1.0
    # Quantization-aware training
    qat_start_epoch: int = 2   # Begin QAT after this many full-precision epochs
    quantize_every_n_steps: int = 10  # Re-quantize weights every N gradient steps
    # Output
    output_dir: str = "checkpoints"
    model_name: str = "bitnet_model"
    # Signing key path (Ed25519 private key in PEM format)
    signing_key_path: Optional[str] = None


# ─────────────────────────────────────────────────────────────────────────────
# Model Benchmarks
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class ModelBenchmarks:
    """Performance benchmarks for a trained BitNet model."""
    model_path: str
    model_size_mb: float
    # Latency (milliseconds)
    npu_latency_ms: Optional[float]
    cpu_latency_ms: float
    gpu_latency_ms: Optional[float]
    # Memory
    peak_ram_mb: float
    # Accuracy
    val_loss: float
    val_perplexity: float
    # Compliance targets (Requirement 21)
    meets_npu_target: bool   # <500ms on NPU
    meets_cpu_target: bool   # <2s on CPU
    meets_size_target: bool  # <model-specific limit


def benchmark_model(
    model: BitNetTransformer,
    model_path: str,
    val_loss: float,
    target_size_mb: float = 300.0,
    warmup_runs: int = 5,
    benchmark_runs: int = 20,
) -> ModelBenchmarks:
    """
    Benchmark a trained BitNet model for latency, memory, and accuracy.

    Args:
        model:          The trained BitNetTransformer.
        model_path:     Path where the model is saved.
        val_loss:       Validation loss from training.
        target_size_mb: Maximum allowed model size for this model type.
        warmup_runs:    Number of warm-up inference passes.
        benchmark_runs: Number of timed inference passes.

    Returns:
        ModelBenchmarks dataclass with all metrics populated.
    """
    model.eval()
    model_size_mb = os.path.getsize(model_path) / (1024 ** 2) if os.path.exists(model_path) else 0.0

    # Create a dummy input.
    dummy = torch.randint(0, model.vocab_size, (1, 128))

    device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
    model = model.to(device)
    dummy = dummy.to(device)

    # Warm up.
    with torch.no_grad():
        for _ in range(warmup_runs):
            _ = model(dummy)

    # CPU benchmark.
    cpu_model = model.to("cpu")
    cpu_dummy = dummy.to("cpu")
    with torch.no_grad():
        start = time.perf_counter()
        for _ in range(benchmark_runs):
            _ = cpu_model(cpu_dummy)
        cpu_latency_ms = (time.perf_counter() - start) * 1000 / benchmark_runs

    # GPU benchmark (if available).
    gpu_latency_ms: Optional[float] = None
    if torch.cuda.is_available():
        gpu_model = model.to("cuda")
        gpu_dummy = dummy.to("cuda")
        with torch.no_grad():
            start = time.perf_counter()
            for _ in range(benchmark_runs):
                _ = gpu_model(gpu_dummy)
            torch.cuda.synchronize()
            gpu_latency_ms = (time.perf_counter() - start) * 1000 / benchmark_runs

    # Peak RAM estimate (model parameter bytes).
    param_bytes = sum(p.numel() * p.element_size() for p in model.parameters())
    peak_ram_mb = param_bytes / (1024 ** 2)

    val_perplexity = torch.exp(torch.tensor(val_loss)).item()

    return ModelBenchmarks(
        model_path=model_path,
        model_size_mb=model_size_mb,
        npu_latency_ms=None,          # NPU requires device-specific integration
        cpu_latency_ms=cpu_latency_ms,
        gpu_latency_ms=gpu_latency_ms,
        peak_ram_mb=peak_ram_mb,
        val_loss=val_loss,
        val_perplexity=val_perplexity,
        meets_npu_target=npu_latency_ms is not None,  # Only True when NPU benchmark was measured
        meets_cpu_target=cpu_latency_ms < 2000.0,
        meets_size_target=model_size_mb <= target_size_mb,
    )


# ─────────────────────────────────────────────────────────────────────────────
# Trainer
# ─────────────────────────────────────────────────────────────────────────────

class BitNetTrainer:
    """
    Quantization-Aware Trainer for BitNet models.

    Implements:
      - Full-precision warm-up followed by QAT
      - Weight quantization after each optimizer step
      - Checkpoint saving with model integrity hashes
      - TorchScript export for mobile deployment
    """

    def __init__(self, config: TrainingConfig):
        self.config = config
        self.device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
        self.output_dir = Path(config.output_dir)
        self.output_dir.mkdir(parents=True, exist_ok=True)

        logger.info("BitNetTrainer initialised. Device: %s", self.device)

    def build_model(self) -> BitNetTransformer:
        """Construct a fresh BitNetTransformer from training config."""
        cfg = self.config
        return BitNetTransformer(
            vocab_size=cfg.vocab_size,
            d_model=cfg.d_model,
            n_heads=cfg.n_heads,
            n_layers=cfg.n_layers,
            d_ff=cfg.d_ff,
            max_seq_len=cfg.max_seq_len,
            dropout=cfg.dropout,
        ).to(self.device)

    def train(
        self,
        model: BitNetTransformer,
        train_loader: Any,
        val_loader: Optional[Any] = None,
    ) -> Dict[str, Any]:
        """
        Run the full quantization-aware training loop.

        Args:
            model:        The BitNetTransformer to train.
            train_loader: DataLoader yielding (input_ids, target_ids) batches.
            val_loader:   Optional validation DataLoader.

        Returns:
            Dictionary with training history and final metrics.
        """
        cfg = self.config
        model = model.to(self.device)
        criterion = nn.CrossEntropyLoss()

        optimizer = AdamW(
            model.parameters(),
            lr=cfg.learning_rate,
            weight_decay=cfg.weight_decay,
        )
        scheduler = CosineAnnealingLR(optimizer, T_max=cfg.epochs)

        history: Dict[str, List[float]] = {"train_loss": [], "val_loss": []}
        global_step = 0

        for epoch in range(cfg.epochs):
            model.train()
            epoch_loss = 0.0
            n_batches = 0

            for batch in train_loader:
                input_ids, target_ids = batch
                input_ids = input_ids.to(self.device)
                target_ids = target_ids.to(self.device)

                logits = model(input_ids)  # (B, T, vocab_size)
                # Flatten for cross-entropy.
                loss = criterion(
                    logits.view(-1, cfg.vocab_size),
                    target_ids.view(-1),
                )

                optimizer.zero_grad()
                loss.backward()

                # Gradient clipping.
                nn.utils.clip_grad_norm_(model.parameters(), cfg.grad_clip)
                optimizer.step()

                # Quantization-aware training: re-quantize after each step.
                if epoch >= cfg.qat_start_epoch:
                    if global_step % cfg.quantize_every_n_steps == 0:
                        model.quantize_all_weights()

                epoch_loss += loss.item()
                n_batches += 1
                global_step += 1

            avg_train_loss = epoch_loss / max(n_batches, 1)
            history["train_loss"].append(avg_train_loss)
            scheduler.step()

            # Validation pass.
            val_loss = 0.0
            if val_loader is not None:
                model.eval()
                with torch.no_grad():
                    v_batches = 0
                    for batch in val_loader:
                        input_ids, target_ids = batch
                        logits = model(input_ids.to(self.device))
                        loss = criterion(
                            logits.view(-1, cfg.vocab_size),
                            target_ids.view(-1).to(self.device),
                        )
                        val_loss += loss.item()
                        v_batches += 1
                val_loss /= max(v_batches, 1)
            history["val_loss"].append(val_loss)

            logger.info(
                "Epoch %d/%d — train_loss=%.4f val_loss=%.4f",
                epoch + 1, cfg.epochs, avg_train_loss, val_loss,
            )

            # Save checkpoint.
            self._save_checkpoint(model, epoch, avg_train_loss, val_loss)

        # Final quantization pass before export.
        model.quantize_all_weights()
        return {"history": history, "final_val_loss": val_loss}

    def _save_checkpoint(
        self,
        model: BitNetTransformer,
        epoch: int,
        train_loss: float,
        val_loss: float,
    ) -> Path:
        """Save a training checkpoint with metadata."""
        ckpt_path = self.output_dir / f"{self.config.model_name}_epoch{epoch:03d}.pt"
        torch.save(
            {
                "epoch": epoch,
                "model_state_dict": model.state_dict(),
                "train_loss": train_loss,
                "val_loss": val_loss,
                "config": asdict(self.config),
            },
            ckpt_path,
        )
        logger.info("Checkpoint saved: %s", ckpt_path)
        return ckpt_path

    def export_for_mobile(self, model: BitNetTransformer) -> Path:
        """
        Export the model as a TorchScript file for mobile deployment.

        The exported file is cryptographically signed (HMAC-SHA256 using the
        configured signing key) so that the runtime can verify integrity before
        loading (Requirement 21, AC 15).

        Returns:
            Path to the exported .ptl file.
        """
        model.eval()
        model.quantize_all_weights()
        model = model.to("cpu")

        example_input = torch.randint(0, model.vocab_size, (1, 32))

        try:
            scripted = torch.jit.trace(model, example_input)
        except Exception as e:
            logger.warning("torch.jit.trace failed (%s), falling back to script", e)
            scripted = torch.jit.script(model)

        # Optimise for mobile.
        try:
            from torch.utils.mobile_optimizer import optimize_for_mobile
            optimised = optimize_for_mobile(scripted)
        except ImportError:
            logger.warning("torch.utils.mobile_optimizer not available; skipping")
            optimised = scripted

        output_path = self.output_dir / f"{self.config.model_name}.ptl"
        optimised._save_for_lite_interpreter(str(output_path))

        # Compute and store SHA-256 integrity hash.
        self._sign_model(output_path)

        size_mb = output_path.stat().st_size / (1024 ** 2)
        logger.info("Model exported: %s (%.1f MB)", output_path, size_mb)
        return output_path

    def _sign_model(self, model_path: Path) -> Path:
        """
        Compute SHA-256 of the model file and write a sidecar .sha256 file.
        If a signing key is configured, also write an HMAC-SHA256 signature.

        Returns:
            Path to the .sha256 sidecar file.
        """
        data = model_path.read_bytes()
        sha256 = hashlib.sha256(data).hexdigest()

        sig_path = model_path.with_suffix(".sha256")
        sig_path.write_text(sha256, encoding="utf-8")

        if self.config.signing_key_path:
            key = Path(self.config.signing_key_path).read_bytes()
            mac = hmac.new(key, data, hashlib.sha256).hexdigest()
            mac_path = model_path.with_suffix(".hmac")
            mac_path.write_text(mac, encoding="utf-8")
            logger.info("Model signed with HMAC-SHA256: %s", mac_path)

        logger.info("Model SHA-256: %s → %s", sha256, sig_path)
        return sig_path

    def generate_benchmarks(
        self,
        model: BitNetTransformer,
        model_path: str,
        val_loss: float,
        target_size_mb: float = 300.0,
    ) -> ModelBenchmarks:
        """Generate and log performance benchmarks for a trained model."""
        benchmarks = benchmark_model(
            model, model_path, val_loss, target_size_mb
        )
        logger.info(
            "Benchmarks: size=%.1fMB cpu_latency=%.1fms peak_ram=%.1fMB "
            "cpu_ok=%s size_ok=%s",
            benchmarks.model_size_mb,
            benchmarks.cpu_latency_ms,
            benchmarks.peak_ram_mb,
            benchmarks.meets_cpu_target,
            benchmarks.meets_size_target,
        )
        # Persist benchmark results.
        bench_path = self.output_dir / f"{self.config.model_name}_benchmarks.json"
        bench_path.write_text(
            json.dumps(asdict(benchmarks), indent=2), encoding="utf-8"
        )
        return benchmarks
