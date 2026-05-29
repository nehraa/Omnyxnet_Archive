#!/usr/bin/env python3
"""
Test script for AI features
Tests Translation, Emotion Analysis, and Digital Twin
"""

import asyncio
import numpy as np
import logging
from python.main import MLLayer, MLConfig

logging.basicConfig(
    level=logging.INFO,
    format='[%(asctime)s] %(levelname)s: %(message)s'
)

async def test_translation():
    """Test translation feature"""
    print("\n=== Testing Translation ===")
    
    config = MLConfig(
        enable_translation=True,
        enable_emotion=False,
        enable_digital_twin=False,
        rust_backend_addr="127.0.0.1:9000"
    )
    
    ml_layer = MLLayer(config)
    
    # Create sample audio (1 second at 16kHz)
    sample_audio = np.random.randn(16000).astype(np.float32)
    
    # Test translation
    result = await ml_layer.translate_audio(
        audio=sample_audio,
        source_lang="en",
        target_lang="es",
        preserve_voice=True
    )
    
    if result:
        print(f"✓ Translation successful!")
        print(f"  Source: en, Target: es")
        print(f"  Text: {result['text']}")
        print(f"  Audio shape: {result['audio'].shape}")
    else:
        print("✗ Translation failed")

async def test_emotion():
    """Test emotion analysis feature"""
    print("\n=== Testing Emotion Analysis ===")
    
    config = MLConfig(
        enable_translation=False,
        enable_emotion=True,
        enable_digital_twin=False,
        rust_backend_addr="127.0.0.1:9000"
    )
    
    ml_layer = MLLayer(config)
    
    # Create sample audio
    sample_audio = np.random.randn(16000).astype(np.float32)
    
    # Test emotion analysis
    emotions = await ml_layer.analyze_emotion(sample_audio)
    
    if emotions:
        print(f"✓ Emotion analysis successful!")
        print(f"  Detected emotions:")
        for emotion, prob in sorted(emotions.items(), key=lambda x: x[1], reverse=True)[:3]:
            print(f"    {emotion}: {prob*100:.1f}%")
    else:
        print("✗ Emotion analysis failed")

async def test_digital_twin():
    """Test Digital Twin feature"""
    print("\n=== Testing Digital Twin ===")
    
    config = MLConfig(
        enable_translation=False,
        enable_emotion=False,
        enable_digital_twin=True,
        user_id="test_user",
        rust_backend_addr="127.0.0.1:9000"
    )
    
    ml_layer = MLLayer(config)
    
    # Training data
    conversation_data = [
        {"message": "Hello, how are you?", "response": "I'm doing great, thanks!"},
        {"message": "What's your favorite color?", "response": "I love blue!"},
        {"message": "Tell me a joke", "response": "Why did the chicken cross the road? To get to the other side!"},
    ]
    
    # Train Digital Twin
    print("Training Digital Twin...")
    progress = await ml_layer.train_digital_twin(conversation_data, epochs=5)
    print(f"✓ Training complete: {progress*100:.1f}%")
    
    # Test response generation
    test_message = "Hello there!"
    response = await ml_layer.digital_twin_respond(test_message)
    
    if response:
        print(f"✓ Digital Twin response:")
        print(f"  Input: {test_message}")
        print(f"  Output: {response}")
    else:
        print("✗ Digital Twin response failed")

async def main():
    """Run all tests"""
    print("=" * 60)
    print("OmnyxNet AI Features Test Suite")
    print("=" * 60)
    
    try:
        await test_translation()
        await test_emotion()
        await test_digital_twin()
        
        print("\n" + "=" * 60)
        print("All tests completed!")
        print("=" * 60)
    except Exception as e:
        print(f"\n✗ Test failed with error: {e}")
        import traceback
        traceback.print_exc()

if __name__ == "__main__":
    asyncio.run(main())
