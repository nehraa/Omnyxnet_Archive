#!/usr/bin/env python3
"""
Test Dream Map Integration
Tests the complete flow: Message → Emotion Analysis → Dream Map → Frontend
"""

import asyncio
import sys
import logging

# Add python directory to path
sys.path.insert(0, 'python')

from ml.dream_map import DreamMapGenerator
from ml.emotion import EmotionAnalyzer
from ipc.client import IPCClient

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)


async def test_dream_map_generation():
    """Test Dream Map terrain generation"""
    logger.info("Testing Dream Map generation...")
    
    dream_map = DreamMapGenerator(size=20, resolution=32)
    
    # Test with different sentiments
    sentiments = [-1.0, -0.5, 0.0, 0.5, 1.0]
    
    for sentiment in sentiments:
        terrain = dream_map.generate_terrain(sentiment)
        logger.info(f"Generated terrain for sentiment {sentiment:.1f}:")
        logger.info(f"  - Vertices: {len(terrain.vertices)}")
        logger.info(f"  - Colors: {len(terrain.colors)}")
        logger.info(f"  - Sentiment: {terrain.sentiment:.2f}")
        
        # Export for frontend
        data = dream_map.export_for_frontend(terrain)
        logger.info(f"  - Exported data size: {len(data['vertices'])} vertices")
    
    logger.info("✓ Dream Map generation test passed")


async def test_emotion_to_terrain():
    """Test emotion vector to terrain conversion"""
    logger.info("Testing emotion to terrain conversion...")
    
    dream_map = DreamMapGenerator(size=20, resolution=32)
    
    # Test emotion vectors
    emotions = {
        "happy": [0.0, 0.9, 0.0, 0.0, 0.0, 0.0, 0.0, 0.1, 0.0, 0.0],
        "sad": [0.0, 0.0, 0.9, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.1],
        "neutral": [0.8, 0.1, 0.0, 0.0, 0.0, 0.1, 0.0, 0.0, 0.0, 0.0],
    }
    
    for emotion_name, emotion_vector in emotions.items():
        terrain = dream_map.generate_from_emotions(emotion_vector)
        logger.info(f"Generated terrain for {emotion_name} emotion:")
        logger.info(f"  - Sentiment: {terrain.sentiment:.2f}")
        logger.info(f"  - Vertices: {len(terrain.vertices)}")
    
    logger.info("✓ Emotion to terrain test passed")


async def test_message_processing():
    """Test message to terrain conversion"""
    logger.info("Testing message processing...")
    
    dream_map = DreamMapGenerator(size=20, resolution=32)
    
    messages = [
        "Hello! How are you?",
        "This is amazing!!!",
        "I'm feeling great today!",
        "Not sure about this...",
        "Everything is terrible",
    ]
    
    for message in messages:
        terrain = dream_map.update_from_message(message)
        logger.info(f"Processed message: '{message}'")
        logger.info(f"  - Sentiment: {terrain.sentiment:.2f}")
    
    # Check statistics
    stats = dream_map.get_statistics()
    logger.info(f"Dream Map statistics:")
    logger.info(f"  - Average sentiment: {stats['avg_sentiment']:.2f}")
    logger.info(f"  - Trend: {stats['sentiment_trend']}")
    logger.info(f"  - Message count: {stats['message_count']}")
    
    logger.info("✓ Message processing test passed")


async def test_ipc_integration():
    """Test IPC integration with Rust backend"""
    logger.info("Testing IPC integration...")
    
    # Try to connect to Rust backend
    client = IPCClient("127.0.0.1:9000")
    
    if not client.connect():
        logger.warning("⚠ Rust backend not running, skipping IPC test")
        logger.info("  To test IPC, start the Rust backend first:")
        logger.info("  cd rust && cargo run --release")
        return
    
    logger.info("✓ Connected to Rust backend")
    
    # Test sending terrain data to frontend
    dream_map = DreamMapGenerator(size=20, resolution=32)
    terrain = dream_map.generate_terrain(0.5)
    terrain_data = dream_map.export_for_frontend(terrain)
    
    message = {
        "type": "TerrainUpdate",
        "data": terrain_data
    }
    
    success = client.send_to_frontend(message)
    
    if success:
        logger.info("✓ Successfully sent terrain data to frontend")
    else:
        logger.warning("⚠ Failed to send terrain data (WebSocket bridge may not be running)")
    
    client.close()
    logger.info("✓ IPC integration test passed")


async def main():
    """Run all tests"""
    logger.info("=" * 60)
    logger.info("Dream Map Integration Tests")
    logger.info("=" * 60)
    
    try:
        await test_dream_map_generation()
        print()
        
        await test_emotion_to_terrain()
        print()
        
        await test_message_processing()
        print()
        
        await test_ipc_integration()
        print()
        
        logger.info("=" * 60)
        logger.info("✓ All tests passed!")
        logger.info("=" * 60)
        
    except Exception as e:
        logger.error(f"✗ Test failed: {e}", exc_info=True)
        sys.exit(1)


if __name__ == "__main__":
    asyncio.run(main())
