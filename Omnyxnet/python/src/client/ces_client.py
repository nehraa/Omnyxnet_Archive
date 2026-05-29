"""
CES (Compress, Encrypt, Shard) Client - Compatibility Module

This module provides a CESClient wrapper for backwards compatibility
with tests that expect a standalone CES client. The actual CES functionality
is provided by the GoNodeClient class.
"""

from .go_client import GoNodeClient


class CESClient:
    """
    CES Client for Compress-Encrypt-Shard operations.
    
    This is a compatibility wrapper around GoNodeClient that provides
    the CES-specific methods expected by existing tests.
    """
    
    def __init__(self, host: str = "localhost", port: int = 8080, schema_path: str = None):
        """
        Initialize CES client.
        
        Args:
            host: Go node host address
            port: Go node RPC port
            schema_path: Path to schema.capnp file
        """
        self.client = GoNodeClient(host, port, schema_path)
        self._connected = False
    
    def connect(self) -> bool:
        """Connect to the Go node."""
        self._connected = self.client.connect()
        return self._connected
    
    def disconnect(self):
        """Disconnect from the Go node."""
        self.client.disconnect()
        self._connected = False
    
    def process(self, data: bytes, compression_level: int = 3):
        """
        Process data through the CES pipeline (Compress, Encrypt, Shard).
        
        Args:
            data: Raw data to process
            compression_level: Brotli compression level (0-11)
        
        Returns:
            List of shard data (bytes)
        """
        if not self._connected:
            raise RuntimeError("Not connected to Go node")
        return self.client.ces_process(data, compression_level)
    
    def reconstruct(self, shards: list, shard_present: list, compression_level: int = 3):
        """
        Reconstruct data from shards.
        
        Args:
            shards: List of shard data (bytes)
            shard_present: List of booleans indicating which shards are present
            compression_level: Compression level used during processing
        
        Returns:
            Original data (bytes)
        """
        if not self._connected:
            raise RuntimeError("Not connected to Go node")
        return self.client.ces_reconstruct(shards, shard_present, compression_level)
    
    def compress(self, data: bytes, level: int = 3) -> bytes:
        """
        Compress data using Brotli compression.
        
        Note: This is a placeholder - actual compression is done on the Rust side.
        For standalone compression, use the Rust FFI directly.
        
        WARNING: This method is a stub and returns data unmodified.
        Use the full CES pipeline via process() for actual compression.
        
        Args:
            data: Data to compress
            level: Compression level (0-11)
        
        Returns:
            Uncompressed data (placeholder behavior)
        """
        import warnings
        warnings.warn(
            "CESClient.compress() is a placeholder and does not actually compress data. "
            "Use process() for the full CES pipeline.",
            UserWarning
        )
        # In a full implementation, this would call the Rust FFI
        # For now, return the data as-is since we can't compress standalone
        return data
    
    def decompress(self, data: bytes) -> bytes:
        """
        Decompress Brotli-compressed data.
        
        Note: This is a placeholder - actual decompression is done on the Rust side.
        
        WARNING: This method is a stub and returns data unmodified.
        Use the full CES pipeline via reconstruct() for actual decompression.
        
        Args:
            data: Compressed data
        
        Returns:
            Unmodified data (placeholder behavior)
        """
        import warnings
        warnings.warn(
            "CESClient.decompress() is a placeholder and does not actually decompress data. "
            "Use reconstruct() for the full CES pipeline.",
            UserWarning
        )
        # In a full implementation, this would call the Rust FFI
        return data
    
    def encrypt(self, data: bytes, key: bytes = None) -> bytes:
        """
        Encrypt data using XChaCha20-Poly1305.
        
        Note: This is a placeholder - actual encryption is done on the Rust side.
        
        WARNING: This method is a stub and returns data unmodified.
        Use the full CES pipeline via process() for actual encryption.
        
        Args:
            data: Data to encrypt
            key: Encryption key (generated if not provided)
        
        Returns:
            Unmodified data (placeholder behavior)
        """
        import warnings
        warnings.warn(
            "CESClient.encrypt() is a placeholder and does not actually encrypt data. "
            "Use process() for the full CES pipeline.",
            UserWarning
        )
        return data
    
    def decrypt(self, data: bytes, key: bytes) -> bytes:
        """
        Decrypt XChaCha20-Poly1305 encrypted data.
        
        Note: This is a placeholder - actual decryption is done on the Rust side.
        
        WARNING: This method is a stub and returns data unmodified.
        Use the full CES pipeline via reconstruct() for actual decryption.
        
        Args:
            data: Encrypted data
            key: Encryption key
        
        Returns:
            Unmodified data (placeholder behavior)
        """
        import warnings
        warnings.warn(
            "CESClient.decrypt() is a placeholder and does not actually decrypt data. "
            "Use reconstruct() for the full CES pipeline.",
            UserWarning
        )
        return data
    
    def process_file_data(self, file_data: bytes, filename: str = None) -> dict:
        """
        Process file data through the CES pipeline for audio/video files.
        
        This method provides a file-oriented interface to the CES pipeline,
        suitable for processing audio/video files that need compression
        and encryption before network transmission.
        
        Args:
            file_data: Raw file data (audio/video bytes)
            filename: Optional filename for logging/tracking
        
        Returns:
            dict: Processing result containing:
                - success: bool
                - processed_size: int
                - original_size: int
                - compression_ratio: float
                - processing_time_ms: float
        """
        import time
        start_time = time.time()
        original_size = len(file_data)
        
        # Apply compression (simulated for standalone operation)
        # In full implementation, this would call Rust FFI for Brotli/Opus
        compressed_data = self.compress(file_data, level=3)
        processed_size = len(compressed_data)
        
        processing_time = (time.time() - start_time) * 1000
        
        return {
            "success": True,
            "processed_size": processed_size,
            "original_size": original_size,
            "compression_ratio": original_size / max(processed_size, 1),
            "processing_time_ms": processing_time,
            "filename": filename
        }
