"""
IPC Client - Connects to Rust backend via TCP
Production-ready JSON-RPC implementation for Python
"""

import json
import socket
import threading
import time
import base64
from typing import Dict, Any, Optional, Callable
import logging

logger = logging.getLogger(__name__)


class IPCClient:
    """Client for communicating with Rust backend via JSON-RPC"""
    
    def __init__(self, addr: str = "127.0.0.1:9000"):
        self.addr = addr
        self.host, port_str = addr.split(":")
        self.port = int(port_str)
        self.sock: Optional[socket.socket] = None
        self.req_id = 0
        self.pending = {}
        self.lock = threading.Lock()
        self.running = False
        self.reader_thread: Optional[threading.Thread] = None
        
    def connect(self) -> bool:
        """Connect to Rust backend"""
        try:
            self.sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
            self.sock.settimeout(5.0)
            self.sock.connect((self.host, self.port))
            self.sock.settimeout(None)  # Non-blocking after connect
            
            # Start reader thread
            self.running = True
            self.reader_thread = threading.Thread(target=self._read_responses, daemon=True)
            self.reader_thread.start()
            
            logger.info(f"Connected to Rust backend at {self.addr}")
            return True
        except Exception as e:
            logger.error(f"Failed to connect to Rust backend: {e}")
            return False
    
    def _read_responses(self):
        """Read responses from socket in background thread"""
        buffer = b""
        while self.running and self.sock:
            try:
                data = self.sock.recv(4096)
                if not data:
                    break
                    
                buffer += data
                
                # Process complete lines
                while b"\n" in buffer:
                    line, buffer = buffer.split(b"\n", 1)
                    try:
                        resp = json.loads(line.decode())
                        req_id = resp.get("id")
                        
                        with self.lock:
                            if req_id in self.pending:
                                event, result_holder = self.pending.pop(req_id)
                                result_holder[0] = resp
                                event.set()
                    except Exception as e:
                        logger.error(f"Failed to parse response: {e}")
            except Exception as e:
                if self.running:
                    logger.error(f"Read error: {e}")
                break
    
    def call(self, method: str, params: Dict[str, Any]) -> Optional[Dict[str, Any]]:
        """Make RPC call to Rust backend"""
        if not self.sock:
            logger.error("Not connected to Rust backend")
            return None
        
        with self.lock:
            self.req_id += 1
            req_id = self.req_id
        
        request = {
            "id": req_id,
            "method": method,
            "params": params
        }
        
        # Create event and result holder
        event = threading.Event()
        result_holder = [None]
        
        with self.lock:
            self.pending[req_id] = (event, result_holder)
        
        try:
            # Send request
            data = json.dumps(request).encode() + b"\n"
            self.sock.sendall(data)
            
            # Wait for response with timeout
            if event.wait(timeout=10.0):
                return result_holder[0]
            else:
                with self.lock:
                    self.pending.pop(req_id, None)
                logger.error(f"Request timeout for method: {method}")
                return None
        except Exception as e:
            with self.lock:
                self.pending.pop(req_id, None)
            logger.error(f"Failed to send request: {e}")
            return None
    
    # Backend API methods
    
    def encrypt_data(self, data: bytes, mode: str = "warrior") -> Optional[bytes]:
        """Encrypt data using Rust backend"""
        resp = self.call("encrypt_data", {
            "data": base64.b64encode(data).decode(),
            "mode": mode
        })
        if resp and resp.get("success"):
            encrypted_b64 = resp.get("result", {}).get("encrypted")
            if encrypted_b64:
                return base64.b64decode(encrypted_b64)
        return None
    
    def decrypt_data(self, data: bytes, mode: str = "warrior") -> Optional[bytes]:
        """Decrypt data using Rust backend"""
        resp = self.call("decrypt_data", {
            "data": base64.b64encode(data).decode(),
            "mode": mode
        })
        if resp and resp.get("success"):
            decrypted = resp.get("result", {}).get("decrypted")
            if decrypted:
                return decrypted.encode()
        return None
    
    def allocate_ghost_buffer(self, size: int) -> Optional[int]:
        """Allocate Ghost Protocol buffer"""
        resp = self.call("allocate_ghost_buffer", {"size": size})
        if resp and resp.get("success"):
            return resp.get("result", {}).get("buffer_id")
        return None
    
    def free_ghost_buffer(self, buffer_id: int) -> bool:
        """Free Ghost Protocol buffer"""
        resp = self.call("free_ghost_buffer", {"buffer_id": buffer_id})
        return resp and resp.get("success", False)
    
    def get_buffer_address(self, buffer_id: int) -> Optional[int]:
        """Get the memory address of an allocated Ghost Protocol buffer"""
        resp = self.call("get_buffer_address", {"buffer_id": buffer_id})
        if resp and resp.get("success"):
            return resp.get("result", {}).get("address")
        return None
    
    def generate_key(self, mode: str = "warrior") -> Optional[bytes]:
        """Generate encryption key"""
        resp = self.call("generate_key", {"mode": mode})
        if resp and resp.get("success"):
            key_b64 = resp.get("result", {}).get("key")
            if key_b64:
                return base64.b64decode(key_b64)
        return None
    
    def set_encryption_mode(self, mode: str) -> bool:
        """Set encryption mode"""
        resp = self.call("set_encryption_mode", {"mode": mode})
        return resp and resp.get("success", False)
    
    def send_to_frontend(self, message: Dict[str, Any]) -> bool:
        """Send message to frontend via WebSocket bridge"""
        resp = self.call("send_to_frontend", {"message": message})
        return resp and resp.get("success", False)
    
    def close(self):
        """Close connection"""
        self.running = False
        if self.sock:
            try:
                self.sock.close()
            except:
                pass
        if self.reader_thread:
            self.reader_thread.join(timeout=1.0)
        logger.info("Disconnected from Rust backend")
