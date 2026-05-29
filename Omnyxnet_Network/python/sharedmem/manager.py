"""
Shared memory manager using memory-mapped files.
Compatible with Go implementation.
"""

import mmap
import os
import ctypes
import contextlib


class SharedMemoryManager:
    """Manages shared memory for zero-copy communication"""
    
    def __init__(self, path: str, size: int = 100 * 1024 * 1024):
        self.path = path
        self.size = size
        self.file = None
        self.mm = None
        
        # Open file
        if not os.path.exists(path):
            # Create if not exists
            with open(path, "wb") as f:
                f.truncate(size)
        
        self.file = open(path, "r+b")
        
        # Ensure file is the correct size
        self.file.seek(0, 2)  # Seek to end
        current_size = self.file.tell()
        if current_size < size:
            self.file.truncate(size)
        self.file.seek(0)
        
        # Memory map
        self.mm = mmap.mmap(self.file.fileno(), size)
    
    def write(self, offset: int, data: bytes):
        """Write data to shared memory at offset"""
        if offset < 0 or offset + len(data) > self.size:
            raise ValueError(f"Write out of bounds: offset {offset}, len {len(data)}, size {self.size}")
        
        self.mm.seek(offset)
        self.mm.write(data)
    
    def read(self, offset: int, size: int) -> bytes:
        """Read data from shared memory at offset"""
        if offset < 0 or offset + size > self.size:
            raise ValueError(f"Read out of bounds: offset {offset}, size {size}, size {self.size}")
        
        self.mm.seek(offset)
        return self.mm.read(size)
    
    def get_address(self, offset: int = 0) -> int:
        """Return the absolute memory address at the given offset within the mapping.

        This mirrors Go's sharedmem.Manager.GetPointer() and is required for
        Req 14 (Memory Address Passing): Python can pass this integer address
        to the Go layer so the Go side can read/write the shared region without
        an extra copy.

        Args:
            offset: Byte offset from the start of the mapping (default 0).

        Returns:
            Integer memory address (suitable for ctypes pointer construction).
        """
        if offset < 0 or offset >= self.size:
            raise ValueError(f"Offset out of bounds: {offset}, size {self.size}")
        buf = (ctypes.c_char * self.size).from_buffer(self.mm)
        return ctypes.addressof(buf) + offset
    
    def close(self):
        """Close shared memory"""
        if self.mm:
            self.mm.close()
        if self.file:
            self.file.close()


@contextlib.contextmanager
def shared_memory(path: str, size: int = 100 * 1024 * 1024):
    """Context manager for shared memory"""
    manager = SharedMemoryManager(path, size)
    try:
        yield manager
    finally:
        manager.close()
