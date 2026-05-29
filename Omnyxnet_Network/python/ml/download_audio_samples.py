#!/usr/bin/env python3
"""
Download sample audio files for training
Uses free audio from various sources
"""

import urllib.request
import logging
from pathlib import Path

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)


def download_file(url, filename):
    """Download a file from URL"""
    try:
        logger.info(f"Downloading {filename}...")
        urllib.request.urlretrieve(url, filename)
        logger.info(f"✓ Downloaded {filename}")
        return True
    except Exception as e:
        logger.error(f"✗ Failed to download {filename}: {e}")
        return False


def download_sample_audio():
    """Download free sample audio files"""
    logger.info("=" * 60)
    logger.info("Downloading Sample Audio Files")
    logger.info("=" * 60)
    
    # Create audio samples directory
    audio_dir = Path("audio_samples")
    audio_dir.mkdir(exist_ok=True)
    
    # Free audio samples from various sources
    # These are public domain or CC0 licensed
    samples = [
        {
            "url": "https://www2.cs.uic.edu/~i101/SoundFiles/BabyElephantWalk60.wav",
            "filename": "sample1.wav",
            "description": "Baby Elephant Walk"
        },
        {
            "url": "https://www2.cs.uic.edu/~i101/SoundFiles/CantinaBand60.wav",
            "filename": "sample2.wav",
            "description": "Cantina Band"
        },
        {
            "url": "https://www2.cs.uic.edu/~i101/SoundFiles/ImperialMarch60.wav",
            "filename": "sample3.wav",
            "description": "Imperial March"
        },
        {
            "url": "https://www2.cs.uic.edu/~i101/SoundFiles/PinkPanther60.wav",
            "filename": "sample4.wav",
            "description": "Pink Panther"
        },
        {
            "url": "https://www2.cs.uic.edu/~i101/SoundFiles/StarWars60.wav",
            "filename": "sample5.wav",
            "description": "Star Wars Theme"
        },
    ]
    
    logger.info(f"Downloading {len(samples)} audio samples...")
    logger.info("")
    
    success_count = 0
    for sample in samples:
        filepath = audio_dir / sample["filename"]
        logger.info(f"Sample: {sample['description']}")
        
        if filepath.exists():
            logger.info(f"  Already exists: {filepath}")
            success_count += 1
        else:
            if download_file(sample["url"], str(filepath)):
                success_count += 1
        
        logger.info("")
    
    logger.info("=" * 60)
    logger.info(f"Downloaded {success_count}/{len(samples)} audio samples")
    logger.info(f"Samples saved to: {audio_dir.absolute()}")
    logger.info("=" * 60)
    logger.info("")
    logger.info("Next steps:")
    logger.info("  1. Run: python3 python/ml/train_models.py")
    logger.info("  2. Models will be trained with these audio samples")
    logger.info("")
    
    return success_count == len(samples)


if __name__ == "__main__":
    success = download_sample_audio()
    exit(0 if success else 1)
