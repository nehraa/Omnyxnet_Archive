import torch
import torch.nn as nn
import torch.optim as optim
import numpy as np
import os
import time
from typing import Tuple, List

from bitnet.model import BitNetModel
from feature_extractor import FeatureExtractor

def generate_synthetic_data(num_samples: int = 10000) -> Tuple[torch.Tensor, torch.Tensor, torch.Tensor]:
    """
    Generates synthetic network metrics data for training.
    
    Features (15):
    - latency (ms)
    - throughput (bps)
    - packet_loss (%)
    - error_rate
    - variance_latency
    - trend_latency
    - ... (from FeatureExtractor)
    
    Targets:
    - health_score (0-1): 1 is healthy, 0 is failed
    - resource_availability (0-1): 1 is fully available
    """
    print(f"Generating {num_samples} synthetic samples...")
    
    # Random metrics
    # Latency: generally 20-200ms, outliers up to 1000ms
    latency = np.random.gamma(shape=2, scale=30, size=num_samples) + 20
    
    # Throughput: 1KB/s to 100MB/s, log-normal distribution
    throughput = np.random.lognormal(mean=10, sigma=2, size=num_samples)
    
    # Packet loss: 0-1%, outliers up to 20%
    packet_loss = np.random.beta(a=0.5, b=20, size=num_samples)
    
    # Error count: Poisson distribution
    error_count = np.random.poisson(lam=0.5, size=num_samples)
    
    # Generate features tensor (simulated output of FeatureExtractor)
    # 15 features total
    features = np.zeros((num_samples, 15), dtype=np.float32)
    
    # Fill basic metrics (normalized)
    features[:, 0] = latency / 1000.0  # Normalized latency
    features[:, 1] = np.log1p(throughput) / 20.0 # Log-normalized throughput
    features[:, 2] = packet_loss # Packet loss is already 0-1 (mostly)
    features[:, 3] = error_count / 10.0 # Normalized error count
    
    # Fill derived features with some correlations
    # High latency variation -> unstable
    features[:, 4] = np.random.rand(num_samples) * (features[:, 0] * 0.5) 
    
    # Trends
    features[:, 5] = np.random.randn(num_samples) * 0.1
    
    # Convert to tensor
    X = torch.tensor(features, dtype=torch.float32)
    
    # Generate labels based on rules (to make model learnable)
    # Rule 1: High latency (>500ms) or High packet loss (>5%) -> Unhealthy
    unhealthy_mask = (latency > 500) | (packet_loss > 0.05) | (error_count > 5)
    
    # Rule 2: High throughput -> High resource availability
    high_resource_mask = (throughput > 1000000) & (~unhealthy_mask)
    
    # Health targets: [availability_prob (0-1), uptime_minutes]
    y_health = np.zeros((num_samples, 2), dtype=np.float32)
    # Availability
    y_health[unhealthy_mask, 0] = np.random.uniform(0.0, 0.4, size=np.sum(unhealthy_mask))
    y_health[~unhealthy_mask, 0] = np.random.uniform(0.7, 1.0, size=np.sum(~unhealthy_mask))
    # Uptime (correlated with availability)
    y_health[:, 1] = y_health[:, 0] * 1000.0 * np.random.uniform(0.8, 1.2, size=num_samples)
    
    # Resource targets: [cpu_pct (0-100), mem_mb, bw_mbps]
    y_resource = np.zeros((num_samples, 3), dtype=np.float32)
    
    # Base resource score (0-1)
    base_resource = np.random.uniform(0.0, 1.0, size=num_samples)
    base_resource[high_resource_mask] = np.random.uniform(0.8, 1.0, size=np.sum(high_resource_mask))
    base_resource[unhealthy_mask] *= 0.3
    
    y_resource[:, 0] = base_resource * 100.0 # CPU %
    y_resource[:, 1] = base_resource * 16384.0 # Mem MB (max 16GB)
    y_resource[:, 2] = base_resource * 1000.0 # BW Mbps (max 1Gbps)
    
    Y_health = torch.tensor(y_health, dtype=torch.float32)
    Y_resource = torch.tensor(y_resource, dtype=torch.float32)
    
    return X, Y_health, Y_resource

def train():
    # Hyperparameters
    input_dim = 15
    hidden_dim = 64
    learning_rate = 0.001
    epochs = 20
    batch_size = 32
    
    # Create model
    model = BitNetModel(input_dim=input_dim, hidden_dim=hidden_dim)
    print("Model created.")
    
    # Optimizers
    optimizer = optim.Adam(model.parameters(), lr=learning_rate)
    criterion = nn.MSELoss()
    
    # Data
    X, Y_health, Y_resource = generate_synthetic_data(10000)
    
    # Training loop
    print("Starting training...")
    start_time = time.time()
    
    for epoch in range(epochs):
        permutation = torch.randperm(X.size()[0])
        
        epoch_loss = 0.0
        
        for i in range(0, X.size()[0], batch_size):
            indices = permutation[i:i+batch_size]
            batch_x = X[indices]
            batch_y_health = Y_health[indices]
            batch_y_resource = Y_resource[indices]
            
            # Forward pass
            outputs = model(batch_x)
            
            # Construct prediction tensors for loss calculation
            # Health: [availability_probability, predicted_uptime_minutes]
            pred_health = torch.stack([
                outputs['availability_probability'],
                outputs['predicted_uptime_minutes']
            ], dim=1)
            
            # Resource: [cpu_available_pct, memory_available_mb, bandwidth_available_mbps]
            pred_resource = torch.stack([
                outputs['cpu_available_pct'],
                outputs['memory_available_mb'],
                outputs['bandwidth_available_mbps']
            ], dim=1)
            
            # Loss
            loss_health = criterion(pred_health, batch_y_health)
            loss_resource = criterion(pred_resource, batch_y_resource)
            loss = loss_health + loss_resource
            
            # Backward pass
            optimizer.zero_grad()
            loss.backward()
            optimizer.step()
            
            epoch_loss += loss.item()
            
        print(f"Epoch {epoch+1}/{epochs}, Loss: {epoch_loss / (X.size()[0]/batch_size):.4f}")
        
    print(f"Training completed in {time.time() - start_time:.2f}s")
    
    # Quantize weights for inference (BitNet specific)
    print("Quantizing weights...")
    # For now, we save raw weights. If we implemented rigorous BitNet training,
    # we would use STE (Straight-Through Estimator) and save quantized weights.
    
    # Verify inference
    model.eval()
    with torch.no_grad():
        test_input = X[:1]
        out = model(test_input)
        print("\nTest Inference:")
        print(f"Input Features: {test_input[0]}")
        print(f"Predicted Availability: {out['availability_probability'].item():.4f}")
        print(f"Predicted CPU %: {out['cpu_available_pct'].item():.2f}")
    
    # Save model
    os.makedirs("models", exist_ok=True)
    save_path = "models/bitnet_model.pth"
    torch.save({
        'model_state_dict': model.state_dict(),
        'feature_dim': input_dim,
    }, save_path)
    print(f"Model saved to {save_path}")

if __name__ == "__main__":
    train()
