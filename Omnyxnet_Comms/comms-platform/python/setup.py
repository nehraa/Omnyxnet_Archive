# setup.py — OmnyxNet AI/ML Module
from setuptools import setup, find_packages

setup(
    name="omnyxnet-ai",
    version="0.1.0",
    description="OmnyxNet Communications Platform — AI/ML Module (Python)",
    packages=find_packages(exclude=["tests*"]),
    python_requires=">=3.10",
    install_requires=[
        "torch>=2.0",
        "numpy>=1.24",
        "scipy>=1.10",
        "onnx>=1.14",
        "onnxruntime>=1.15",
    ],
    extras_require={
        "dev": ["pytest>=7.0", "pytest-asyncio>=0.21"],
        "ios": ["coremltools>=7.0"],
        "android": ["ai.onnxruntime>=1.15"],
    },
)
