"""
Digital Twin - Personalized AI proxy
Learns user's communication style and responds when offline
"""

import torch
import torch.nn as nn
import numpy as np
from typing import List, Optional, Dict
import json
import logging

logger = logging.getLogger(__name__)


class DigitalTwin:
    """
    Digital Twin that learns user's communication style
    Can respond on behalf of user when offline
    """
    
    def __init__(self, user_id: str, model_path: str = "models/digital_twin"):
        self.user_id = user_id
        self.model_path = f"{model_path}_{user_id}.pth"
        self.vocab_path = f"{model_path}_{user_id}_vocab.json"
        self.model = None
        self.vocabulary = {}
        self.device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
        self.training_data = []
        logger.info(f"Digital Twin initialized for user {user_id}")
    
    def load_model(self) -> bool:
        """Load Digital Twin model"""
        try:
            if self.model is None:
                # Load vocabulary
                try:
                    with open(self.vocab_path, 'r') as f:
                        self.vocabulary = json.load(f)
                    vocab_size = len(self.vocabulary)
                except FileNotFoundError:
                    logger.warning("Vocabulary not found, using default")
                    vocab_size = 10000
                    self.vocabulary = {str(i): i for i in range(vocab_size)}
                
                # Create model
                self.model = DigitalTwinModel(
                    vocab_size=vocab_size,
                    d_model=256,
                    n_heads=4,
                    n_layers=4
                )
                
                # Load weights
                try:
                    state_dict = torch.load(self.model_path, map_location=self.device)
                    self.model.load_state_dict(state_dict)
                    logger.info(f"Loaded Digital Twin model from {self.model_path}")
                except FileNotFoundError:
                    logger.warning("Model not found, using untrained model")
                
                self.model.to(self.device)
                self.model.eval()
            
            return True
        except Exception as e:
            logger.error(f"Failed to load Digital Twin model: {e}")
            return False
    
    def train(self, conversation_data: List[Dict[str, str]], epochs: int = 10) -> float:
        """
        Train Digital Twin on user's conversation data
        
        Args:
            conversation_data: List of {"message": str, "response": str} pairs
            epochs: Number of training epochs
        
        Returns:
            Training progress (0.0 to 1.0)
        """
        if not self.load_model():
            return 0.0
        
        try:
            logger.info(f"Training Digital Twin on {len(conversation_data)} conversations")
            
            # Add to training data
            self.training_data.extend(conversation_data)
            
            # Build vocabulary from training data
            self._build_vocabulary()
            
            # Prepare training data
            train_pairs = []
            for conv in conversation_data:
                message_ids = self._tokenize(conv["message"])
                response_ids = self._tokenize(conv["response"])
                train_pairs.append((message_ids, response_ids))
            
            # Train model
            self.model.train()
            optimizer = torch.optim.AdamW(self.model.parameters(), lr=1e-4)
            criterion = nn.CrossEntropyLoss()
            
            for epoch in range(epochs):
                total_loss = 0.0
                for message_ids, response_ids in train_pairs:
                    # Convert to tensors
                    message_tensor = torch.tensor([message_ids]).to(self.device)
                    response_tensor = torch.tensor([response_ids]).to(self.device)
                    
                    # Forward pass
                    logits = self.model(message_tensor, response_tensor[:, :-1])
                    
                    # Compute loss
                    loss = criterion(
                        logits.reshape(-1, logits.size(-1)),
                        response_tensor[:, 1:].reshape(-1)
                    )
                    
                    # Backward pass
                    optimizer.zero_grad()
                    loss.backward()
                    optimizer.step()
                    
                    total_loss += loss.item()
                
                progress = (epoch + 1) / epochs
                logger.info(f"Epoch {epoch+1}/{epochs}, Loss: {total_loss/len(train_pairs):.4f}")
            
            # Save model
            self._save_model()
            
            self.model.eval()
            return 1.0
            
        except Exception as e:
            logger.error(f"Training failed: {e}")
            return 0.0
    
    def respond(self, message: str, max_length: int = 50) -> Optional[str]:
        """
        Generate response in user's style
        
        Args:
            message: Input message
            max_length: Maximum response length
        
        Returns:
            Generated response
        """
        if not self.load_model():
            return None
        
        try:
            # Tokenize message
            message_ids = self._tokenize(message)
            message_tensor = torch.tensor([message_ids]).to(self.device)
            
            # Generate response
            with torch.no_grad():
                response_ids = self.model.generate(message_tensor, max_length=max_length)
            
            # Detokenize
            response = self._detokenize(response_ids[0].cpu().numpy())
            
            logger.info(f"Digital Twin response: {response}")
            return response
            
        except Exception as e:
            logger.error(f"Response generation failed: {e}")
            return None
    
    def _build_vocabulary(self):
        """Build vocabulary from training data"""
        word_freq = {}
        for conv in self.training_data:
            for text in [conv["message"], conv["response"]]:
                words = text.lower().split()
                for word in words:
                    word_freq[word] = word_freq.get(word, 0) + 1
        
        # Keep top 10000 words
        sorted_words = sorted(word_freq.items(), key=lambda x: x[1], reverse=True)[:10000]
        self.vocabulary = {word: idx for idx, (word, _) in enumerate(sorted_words)}
        self.vocabulary["<PAD>"] = len(self.vocabulary)
        self.vocabulary["<UNK>"] = len(self.vocabulary)
        self.vocabulary["<SOS>"] = len(self.vocabulary)
        self.vocabulary["<EOS>"] = len(self.vocabulary)
    
    def _tokenize(self, text: str) -> List[int]:
        """Convert text to token IDs"""
        words = text.lower().split()
        return [self.vocabulary.get(word, self.vocabulary.get("<UNK>", 0)) for word in words]
    
    def _detokenize(self, token_ids: np.ndarray) -> str:
        """Convert token IDs to text"""
        id_to_word = {idx: word for word, idx in self.vocabulary.items()}
        words = [id_to_word.get(int(idx), "<UNK>") for idx in token_ids]
        return " ".join(words)
    
    def _save_model(self):
        """Save model and vocabulary"""
        try:
            torch.save(self.model.state_dict(), self.model_path)
            with open(self.vocab_path, 'w') as f:
                json.dump(self.vocabulary, f)
            logger.info(f"Saved Digital Twin model to {self.model_path}")
        except Exception as e:
            logger.error(f"Failed to save model: {e}")


class DigitalTwinModel(nn.Module):
    """BitNet-based Digital Twin model"""
    
    def __init__(self, vocab_size: int, d_model: int, n_heads: int, n_layers: int):
        super().__init__()
        self.d_model = d_model
        self.vocab_size = vocab_size
        
        # Embeddings
        self.embedding = nn.Embedding(vocab_size, d_model)
        self.pos_encoding = nn.Parameter(torch.randn(1, 512, d_model))
        
        # Encoder
        self.encoder = nn.TransformerEncoder(
            nn.TransformerEncoderLayer(d_model, n_heads, dim_feedforward=d_model*4),
            num_layers=n_layers
        )
        
        # Decoder
        self.decoder = nn.TransformerDecoder(
            nn.TransformerDecoderLayer(d_model, n_heads, dim_feedforward=d_model*4),
            num_layers=n_layers
        )
        
        # Output projection
        self.output_proj = nn.Linear(d_model, vocab_size)
    
    def forward(self, src: torch.Tensor, tgt: torch.Tensor) -> torch.Tensor:
        """
        Forward pass
        
        Args:
            src: Source sequence (batch, src_len)
            tgt: Target sequence (batch, tgt_len)
        
        Returns:
            logits: (batch, tgt_len, vocab_size)
        """
        # Embed and add positional encoding
        src_emb = self.embedding(src) + self.pos_encoding[:, :src.size(1), :]
        tgt_emb = self.embedding(tgt) + self.pos_encoding[:, :tgt.size(1), :]
        
        # Encode
        src_emb = src_emb.transpose(0, 1)  # (src_len, batch, d_model)
        memory = self.encoder(src_emb)
        
        # Decode
        tgt_emb = tgt_emb.transpose(0, 1)  # (tgt_len, batch, d_model)
        output = self.decoder(tgt_emb, memory)
        
        # Project to vocabulary
        output = output.transpose(0, 1)  # (batch, tgt_len, d_model)
        logits = self.output_proj(output)
        
        return logits
    
    def generate(self, src: torch.Tensor, max_length: int = 50) -> torch.Tensor:
        """Generate response autoregressively"""
        batch_size = src.size(0)
        
        # Encode source
        src_emb = self.embedding(src) + self.pos_encoding[:, :src.size(1), :]
        src_emb = src_emb.transpose(0, 1)
        memory = self.encoder(src_emb)
        
        # Start with SOS token
        generated = torch.zeros(batch_size, 1, dtype=torch.long, device=src.device)
        
        for _ in range(max_length):
            # Decode
            tgt_emb = self.embedding(generated) + self.pos_encoding[:, :generated.size(1), :]
            tgt_emb = tgt_emb.transpose(0, 1)
            output = self.decoder(tgt_emb, memory)
            output = output.transpose(0, 1)
            
            # Get next token
            logits = self.output_proj(output[:, -1, :])
            next_token = torch.argmax(logits, dim=-1, keepdim=True)
            
            # Append to generated sequence
            generated = torch.cat([generated, next_token], dim=1)
            
            # Stop if EOS token
            if next_token.item() == self.vocab_size - 1:
                break
        
        return generated
