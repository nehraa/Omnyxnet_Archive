"""
Metrics history storage for tracking peer metrics over time.
"""

import time
from typing import Dict, List
from .feature_extractor import Metrics


class MetricsHistory:
    """Stores metrics history for each peer"""
    
    def __init__(self, max_history_minutes: int = 60):
        self.max_history_minutes = max_history_minutes
        self.history: Dict[str, List[Metrics]] = {}
    
    def add_metrics(self, metrics: Metrics):
        """Add metrics to history"""
        peer_id = metrics.peer_id
        
        if peer_id not in self.history:
            self.history[peer_id] = []
        
        self.history[peer_id].append(metrics)
        
        # Trim old metrics
        cutoff_time = time.time() - (self.max_history_minutes * 60)
        self.history[peer_id] = [
            m for m in self.history[peer_id]
            if m.timestamp >= cutoff_time
        ]
    
    def get_history(self, peer_id: str, minutes: int = 5) -> List[Metrics]:
        """Get recent metrics history for a peer"""
        if peer_id not in self.history:
            return []
        
        cutoff_time = time.time() - (minutes * 60)
        return [
            m for m in self.history[peer_id]
            if m.timestamp >= cutoff_time
        ]
    
    def get_all_peer_ids(self) -> List[str]:
        """Get list of all peer IDs with history"""
        return list(self.history.keys())
    
    def remove_peer(self, peer_id: str):
        """Remove peer from history"""
        if peer_id in self.history:
            del self.history[peer_id]
    
    def get_total_metrics_count(self) -> int:
        """Get total number of stored metrics across all peers"""
        return sum(len(metrics_list) for metrics_list in self.history.values())
    
    def trim_all(self):
        """Trim old metrics for all peers"""
        cutoff_time = time.time() - (self.max_history_minutes * 60)
        
        for peer_id in list(self.history.keys()):
            self.history[peer_id] = [
                m for m in self.history[peer_id]
                if m.timestamp >= cutoff_time
            ]
            
            # Remove peer if no metrics left
            if not self.history[peer_id]:
                del self.history[peer_id]
