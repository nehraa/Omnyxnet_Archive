"""Tests for shared memory manager"""

import sys
import os
import pytest
import tempfile

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

from sharedmem.manager import SharedMemoryManager, shared_memory


class TestSharedMemoryManager:
    def test_write_and_read(self):
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=1024)
            data = b"hello shared memory"
            mgr.write(0, data)
            result = mgr.read(0, len(data))
            assert result == data
            mgr.close()
        finally:
            os.unlink(path)

    def test_write_out_of_bounds(self):
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=100)
            with pytest.raises(ValueError):
                mgr.write(-1, b"test")
            with pytest.raises(ValueError):
                mgr.write(99, b"test data that exceeds bounds")
            mgr.close()
        finally:
            os.unlink(path)

    def test_read_out_of_bounds(self):
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=100)
            with pytest.raises(ValueError):
                mgr.read(-1, 10)
            with pytest.raises(ValueError):
                mgr.read(95, 10)
            mgr.close()
        finally:
            os.unlink(path)

    def test_context_manager(self):
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            with shared_memory(path, size=1024) as mgr:
                mgr.write(0, b"test")
                assert mgr.read(0, 4) == b"test"
        finally:
            os.unlink(path)

    def test_multiple_writes_at_different_offsets(self):
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=1024)
            mgr.write(0, b"first")
            mgr.write(100, b"second")
            mgr.write(200, b"third")

            assert mgr.read(0, 5) == b"first"
            assert mgr.read(100, 6) == b"second"
            assert mgr.read(200, 5) == b"third"
            mgr.close()
        finally:
            os.unlink(path)

    def test_get_address_at_zero(self):
        """get_address(0) should return a non-zero integer (Req 14)."""
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=1024)
            addr = mgr.get_address(0)
            assert isinstance(addr, int)
            assert addr != 0
            mgr.close()
        finally:
            os.unlink(path)

    def test_get_address_offset(self):
        """get_address(offset) should differ from get_address(0) by exactly offset."""
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=1024)
            base = mgr.get_address(0)
            assert mgr.get_address(64) == base + 64
            mgr.close()
        finally:
            os.unlink(path)

    def test_get_address_out_of_bounds(self):
        """get_address() with a negative or over-size offset should raise ValueError."""
        with tempfile.NamedTemporaryFile(delete=False) as f:
            path = f.name
        try:
            mgr = SharedMemoryManager(path, size=100)
            with pytest.raises(ValueError):
                mgr.get_address(-1)
            with pytest.raises(ValueError):
                mgr.get_address(100)
            mgr.close()
        finally:
            os.unlink(path)
