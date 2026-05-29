"""
Custom 1-bit neural network using BitNet techniques.
Implements ternary quantization (-1, 0, +1) for weights and 8-bit activations.
"""

import torch
import torch.nn as nn
import torch.nn.functional as F
import numpy as np


def absmean_quantize_weights(weights):
    """
    Quantize weights to ternary values {-1, 0, +1} using absmean quantization.
    This is the core technique from BitNet 1.58.
    """
    # Calculate the mean of absolute values
    gamma = torch.mean(torch.abs(weights))
    
    # Scale weights
    scaled_weights = weights / (gamma + 1e-5)
    
    # Quantize to {-1, 0, +1}
    quantized = torch.sign(torch.round(scaled_weights))
    
    return quantized, gamma


def absmax_quantize_activations(x, bits=8):
    """
    Quantize activations to 8-bit integers using absmax quantization.
    """
    # Calculate the maximum absolute value
    scale = torch.max(torch.abs(x))
    
    # Quantize to [-127, 127] for 8-bit
    if bits == 8:
        max_val = 127
        quantized = torch.clamp(torch.round(x / (scale + 1e-5) * max_val), -max_val, max_val)
    else:
        raise ValueError(f"Unsupported bit width: {bits}")
    
    return quantized, scale


class BitLinear(nn.Module):
    """
    Custom linear layer with 1.58-bit quantization.
    Weights are ternary {-1, 0, +1}, activations are 8-bit.
    """
    
    def __init__(self, in_features, out_features, bias=False):
        super().__init__()
        self.in_features = in_features
        self.out_features = out_features
        
        # Store full-precision weights for training
        self.weight = nn.Parameter(torch.randn(out_features, in_features) * 0.02)
        
        if bias:
            self.bias = nn.Parameter(torch.zeros(out_features))
        else:
            self.register_parameter('bias', None)
        
        # Store quantized weights for inference
        self.quantized_weight = None
        self.weight_scale = None
    
    def quantize(self):
        """Quantize weights for inference."""
        with torch.no_grad():
            self.quantized_weight, self.weight_scale = absmean_quantize_weights(self.weight)
    
    def forward(self, x):
        # Quantize activations to 8-bit
        x_quant, x_scale = absmax_quantize_activations(x, bits=8)
        
        # Use quantized weights if available, otherwise quantize on-the-fly
        if self.quantized_weight is not None:
            w = self.quantized_weight * self.weight_scale
        else:
            w, _ = absmean_quantize_weights(self.weight)
        
        # Perform quantized linear operation
        output = F.linear(x_quant / 127.0 * x_scale, w, self.bias)
        
        return output


class BitNetModel(nn.Module):
    """
    Custom 1-bit neural network for node health and resource prediction.
    
    Architecture:
    - Input: Network metrics features (latency, throughput, packet loss, etc.)
    - Hidden layers with BitLinear and ReLU
    - Multi-task output: health prediction + resource prediction
    """
    
    def __init__(self, input_dim=15, hidden_dim=128, num_hidden_layers=3):
        super().__init__()
        
        self.input_dim = input_dim
        self.hidden_dim = hidden_dim
        
        # Input projection (can use regular linear for first layer)
        self.input_proj = nn.Linear(input_dim, hidden_dim)
        
        # Hidden layers with BitLinear
        self.hidden_layers = nn.ModuleList([
            BitLinear(hidden_dim, hidden_dim, bias=False)
            for _ in range(num_hidden_layers)
        ])
        
        # Layer normalization (no bias, as per BitNet design)
        self.layer_norms = nn.ModuleList([
            nn.LayerNorm(hidden_dim, elementwise_affine=False)
            for _ in range(num_hidden_layers)
        ])
        
        # Multi-task heads
        # Health prediction head
        self.health_head = nn.Sequential(
            BitLinear(hidden_dim, 64, bias=False),
            nn.ReLU(),
            nn.Linear(64, 2)  # availability_probability, predicted_uptime
        )
        
        # Resource prediction head
        self.resource_head = nn.Sequential(
            BitLinear(hidden_dim, 64, bias=False),
            nn.ReLU(),
            nn.Linear(64, 3)  # CPU, memory, bandwidth availability
        )
    
    def forward(self, x):
        # Input projection
        x = self.input_proj(x)
        x = F.relu(x)
        
        # Hidden layers
        for i, (layer, norm) in enumerate(zip(self.hidden_layers, self.layer_norms)):
            residual = x
            x = layer(x)
            x = norm(x)
            x = F.relu(x)
            # Residual connection
            if i > 0:
                x = x + residual
        
        # Multi-task predictions
        health_output = self.health_head(x)
        resource_output = self.resource_head(x)
        
        # Health: [availability_probability, predicted_uptime_minutes]
        availability_prob = torch.sigmoid(health_output[:, 0])
        predicted_uptime = F.relu(health_output[:, 1])
        
        # Resource: [CPU%, memory MB, bandwidth Mbps]
        cpu_avail = torch.sigmoid(resource_output[:, 0]) * 100.0
        mem_avail = F.relu(resource_output[:, 1])
        bw_avail = F.relu(resource_output[:, 2])
        
        return {
            'availability_probability': availability_prob,
            'predicted_uptime_minutes': predicted_uptime,
            'cpu_available_pct': cpu_avail,
            'memory_available_mb': mem_avail,
            'bandwidth_available_mbps': bw_avail
        }
    
    def quantize_for_inference(self):
        """Quantize all BitLinear layers for efficient inference."""
        for module in self.modules():
            if isinstance(module, BitLinear):
                module.quantize()
    
    def get_model_size_mb(self):
        """Calculate model size in MB."""
        total_params = sum(p.numel() for p in self.parameters())
        
        # For ternary weights, each weight takes ~1.58 bits
        # For 8-bit activations and other params, assume 32-bit float
        ternary_params = sum(
            p.numel() for name, p in self.named_parameters()
            if 'weight' in name and isinstance(self._modules.get(name.split('.')[0]), BitLinear)
        )
        
        other_params = total_params - ternary_params
        
        # Calculate size
        ternary_size_mb = (ternary_params * 1.58) / (8 * 1024 * 1024)
        other_size_mb = (other_params * 32) / (8 * 1024 * 1024)
        
        total_size_mb = ternary_size_mb + other_size_mb
        
        return total_size_mb


def create_model(input_dim=15):
    """Create and initialize a BitNet model for node health prediction."""
    model = BitNetModel(input_dim=input_dim, hidden_dim=128, num_hidden_layers=3)
    
    # Print model size
    size_mb = model.get_model_size_mb()
    print(f"Model size: {size_mb:.2f} MB")
    
    return model


if __name__ == "__main__":
    # Test the model
    model = create_model()
    
    # Create dummy input (batch_size=10, features=15)
    x = torch.randn(10, 15)
    
    # Forward pass
    output = model(x)
    
    print("Output shapes:")
    for key, value in output.items():
        print(f"  {key}: {value.shape}")
    
    # Quantize for inference
    model.quantize_for_inference()
    
    # Test inference with quantized model
    with torch.no_grad():
        output_quant = model(x)
    
    print("\nQuantized inference successful!")
    print(f"Availability probabilities: {output_quant['availability_probability'][:5]}")
