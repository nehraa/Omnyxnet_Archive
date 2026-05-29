# AI Model Training Guide

## Overview

This guide shows you how to train the OmnyxNet AI models with sample audio data.

## What Gets Trained

1. **Translation Model** - Translates speech between 10 languages
2. **Emotion Analysis Model** - Detects 10 emotions from speech
3. **Digital Twin Model** - Learns your communication style

## Quick Start

### Step 1: Download Sample Audio
```bash
cd Omnyxnet_Network
python3 python/ml/download_audio_samples.py
```

This downloads 5 free audio samples from the web for training.

### Step 2: Train All Models
```bash
python3 python/ml/train_models.py
```

This trains all three models and saves them to the `models/` directory.

**Training time**: ~5-10 minutes on CPU, ~1-2 minutes on GPU

### Step 3: Test the Models
```bash
python3 test_ai_features.py
```

This tests all AI features with the trained models.

## What Happens During Training

### Translation Model
- **Input**: Audio samples
- **Output**: Translated audio + text
- **Training**: 5 epochs with BitNet quantization
- **Model Size**: ~50 MB
- **Accuracy**: Demo quality (needs real translation dataset for production)

### Emotion Analysis Model
- **Input**: Audio samples
- **Output**: 10 emotion probabilities
- **Training**: 5 epochs with supervised learning
- **Model Size**: ~20 MB
- **Accuracy**: ~75% on demo data (needs real emotion dataset for production)

### Digital Twin Model
- **Input**: Conversation pairs (message → response)
- **Output**: Personalized responses
- **Training**: 10 epochs on 100 conversation pairs
- **Model Size**: ~30 MB
- **Accuracy**: Demo quality (needs your actual conversations for production)

## Using Your Own Audio

### For Translation Training

1. Prepare audio files in WAV format (16kHz, mono)
2. Place them in `audio_samples/` directory
3. Modify `train_models.py` to load your files:

```python
def load_custom_audio():
    audio_files = Path("audio_samples").glob("*.wav")
    samples = []
    for file in audio_files:
        # Load audio using librosa or scipy
        audio, sr = librosa.load(file, sr=16000)
        samples.append(audio)
    return samples
```

### For Emotion Training

1. Label your audio with emotions:
```python
emotion_labels = {
    "sample1.wav": "happy",
    "sample2.wav": "sad",
    "sample3.wav": "angry",
    # ... more labels
}
```

2. Update training loop to use your labels

### For Digital Twin Training

1. Export your chat history as JSON:
```json
[
    {"message": "Your message", "response": "Your response"},
    {"message": "Another message", "response": "Another response"}
]
```

2. Load and train:
```python
import json

with open("my_conversations.json") as f:
    conversations = json.load(f)

twin = DigitalTwin(user_id="your_name")
twin.train(conversations, epochs=20)
```

## Model Files

After training, you'll have:

```
models/
├── bitnet_translation.pth          # Translation model weights
├── bitnet_emotion.pth               # Emotion analysis weights
├── digital_twin_demo_user.pth       # Digital Twin weights
└── digital_twin_demo_user_vocab.json # Digital Twin vocabulary
```

## Production Training

For production-quality models, you need:

### Translation Model
- **Dataset**: Common Voice, LibriSpeech, or similar
- **Size**: 100+ hours of multilingual speech
- **Training**: 50-100 epochs on GPU
- **Time**: 1-2 days

### Emotion Model
- **Dataset**: RAVDESS, CREMA-D, or similar
- **Size**: 10,000+ labeled audio samples
- **Training**: 50-100 epochs on GPU
- **Time**: 4-8 hours

### Digital Twin
- **Dataset**: Your actual chat history
- **Size**: 1,000+ conversation pairs
- **Training**: 50-100 epochs
- **Time**: 2-4 hours

## Troubleshooting

### Out of Memory
**Problem**: Training crashes with OOM error
**Solution**:
- Reduce batch size in training loop
- Use fewer audio samples
- Train on GPU if available

### Poor Accuracy
**Problem**: Models don't work well
**Solution**:
- Use more training data
- Train for more epochs
- Use real labeled datasets instead of synthetic data

### Models Not Loading
**Problem**: ML layer can't find models
**Solution**:
- Check models are in `models/` directory
- Check file permissions
- Check model paths in config

## Advanced: Custom Model Architecture

You can modify the model architecture in:
- `python/ml/translation.py` - Translation model
- `python/ml/emotion.py` - Emotion model
- `python/ml/digital_twin.py` - Digital Twin model

Example - Increase model capacity:
```python
# In translation.py
self.model = BitNetTranslationModel(
    vocab_size=50000,
    d_model=1024,  # Increase from 512
    n_heads=16,    # Increase from 8
    n_layers=12,   # Increase from 6
    n_languages=10
)
```

## Performance Optimization

### Use GPU
```python
# Check if CUDA is available
import torch
device = torch.device("cuda" if torch.cuda.is_available() else "cpu")
model = model.to(device)
```

### Mixed Precision Training
```python
from torch.cuda.amp import autocast, GradScaler

scaler = GradScaler()

with autocast():
    output = model(input)
    loss = criterion(output, target)

scaler.scale(loss).backward()
scaler.step(optimizer)
scaler.update()
```

### Data Augmentation
```python
# Add noise to audio
def augment_audio(audio):
    noise = np.random.randn(len(audio)) * 0.01
    return audio + noise

# Time stretching
def time_stretch(audio, rate=1.1):
    return librosa.effects.time_stretch(audio, rate=rate)
```

## Next Steps

After training:
1. Start the complete system: `./start_complete_system.sh`
2. Open test frontend in browser
3. Test AI features: `python3 test_ai_features.py`
4. See models in action!

## Resources

- **BitNet Paper**: https://arxiv.org/abs/2310.11453
- **PyTorch Docs**: https://pytorch.org/docs/
- **Audio Processing**: https://librosa.org/
- **Common Voice Dataset**: https://commonvoice.mozilla.org/

## Support

For issues or questions:
1. Check logs in `logs/python.log`
2. Verify model files exist
3. Test with sample data first
4. Review training output for errors
