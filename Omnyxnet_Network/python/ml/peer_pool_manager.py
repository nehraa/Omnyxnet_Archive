"""
Peer Pool Manager - maintains target peer count and handles peer lifecycle.
"""

import asyncio
from typing import Dict, List, Optional, Set, Tuple
import logging

from .metrics_history import MetricsHistory
from .bitnet_predictor import BitNetPredictor, NodeHealthPrediction, ResourceAvailability


# Latency thresholds (ms) used to assign peers to approximate network regions.
_REGION_LOCAL_MAX_MS = 50.0
_REGION_REGIONAL_MAX_MS = 150.0

# Desired minimum fraction of peers per region bucket (local/regional/global).
# The pool will request discovery when any bucket is completely empty.
_TARGET_REGION_FRACTIONS = {
    "local": 0.2,
    "regional": 0.3,
    "global": 0.2,
}


class PeerPoolManager:
    """Manages the pool of active peers and drives intelligent peer lifecycle decisions.

    Responsibilities:
    - **Pool size maintenance**: keeps the pool at ``target_count`` peers by
      requesting new peer discovery from the Go layer when below target.
    - **Region balancing**: classifies each peer into a latency bucket
      (``local`` / ``regional`` / ``global``) and requests additional discovery
      when any region is underrepresented.
    - **Health-based eviction**: uses :class:`~ml.bitnet_predictor.BitNetPredictor`
      to predict peer health and churn risk, disconnecting very high-risk peers
      after requesting replacements.
    - **Resource tracking**: maintains per-peer resource availability predictions
      so callers can route work to capable nodes.

    Dependencies are injected via :meth:`set_dependencies` rather than the
    constructor to keep the object usable in unit tests without a full predictor.
    """
    # Peers predicted to have less than this many minutes of remaining uptime are
    # considered "short-lived" and receive an extra churn-risk penalty.
    CHURN_RISK_SHORT_UPTIME_MINUTES = 5.0
    # Peers whose computed churn risk exceeds this threshold will be disconnected
    # proactively once replacement peers have been requested.
    HIGH_CHURN_RISK_THRESHOLD = 0.8
    
    def __init__(self, target_count: int = 20):
        """Create a PeerPoolManager.

        Args:
            target_count: Desired number of active peer connections to maintain.
        """
        self.target_count = target_count

        # Set of peer IDs currently considered active (connected and monitored).
        self.active_peers: Set[str] = set()

        # Latest health predictions keyed by peer_id.  Refreshed each health cycle.
        self.health_predictions: Dict[str, NodeHealthPrediction] = {}

        # Computed churn risk scores (0.0–1.0) derived from health predictions.
        # A score close to 1.0 indicates the peer is likely to disconnect soon.
        self.churn_risk_scores: Dict[str, float] = {}

        # Latest resource availability predictions keyed by peer_id.
        self.resource_predictions: Dict[str, ResourceAvailability] = {}

        # Maps peer_id → latency-bucket: "local" | "regional" | "global".
        # Updated automatically during health checks using observed latency.
        self.peer_regions: Dict[str, str] = {}

        self.logger = logging.getLogger(__name__)
        
        # Optional dependencies injected after construction (allows test isolation).
        self.metrics_history: MetricsHistory = None
        self.predictor: BitNetPredictor = None
        self.go_interface = None  # GoInterface – forwards commands to the Go layer
        
        # Flag cleared by stop() to terminate the maintain_pool() background loop.
        self._running = False
    
    def set_dependencies(self, metrics_history: MetricsHistory, predictor: BitNetPredictor, go_interface=None):
        """Inject runtime dependencies.

        Should be called before :meth:`start`.  Allows the object to be
        constructed and unit-tested independently.

        Args:
            metrics_history: Shared :class:`~ml.metrics_history.MetricsHistory`
                that receives live metrics from the Go layer.
            predictor: :class:`~ml.bitnet_predictor.BitNetPredictor` used for
                health and resource inference.
            go_interface: Optional :class:`~capnproto.comm.GoInterface` used to
                send discovery/disconnect commands to the Go layer.
        """
        self.metrics_history = metrics_history
        self.predictor = predictor
        self.go_interface = go_interface
    
    async def start(self):
        """Start the background peer pool maintenance loop.

        Spawns an asyncio task running :meth:`maintain_pool` that will continue
        until :meth:`stop` is called.
        """
        self._running = True
        self.logger.info(f"Starting peer pool manager (target: {self.target_count} peers)")
        
        # Schedule as an independent task so the caller is not blocked.
        asyncio.create_task(self.maintain_pool())
    
    async def stop(self):
        """Signal the maintenance loop to exit on its next iteration."""
        self._running = False
        self.logger.info("Stopped peer pool manager")
    
    async def maintain_pool(self):
        """Background loop that enforces pool size and region balance every 10 s.

        Each iteration:
        1. Requests peer discovery if the pool is below ``target_count``.
        2. Requests *additional* discovery for underrepresented latency regions.
        3. Runs :meth:`check_peer_health` to evaluate and evict poor peers.
        """
        while self._running:
            try:
                current_count = len(self.active_peers)
                
                # ── Pool size enforcement ────────────────────────────────────
                if current_count < self.target_count:
                    needed = self.target_count - current_count
                    self.logger.info(f"Current peers: {current_count}, target: {self.target_count}, need {needed} more")
                    
                    # Ask the Go layer to initiate DHT/mDNS discovery for
                    # exactly the number of peers we're missing.
                    if self.go_interface:
                        await self.go_interface.initiate_discovery(needed)

                # ── Region balancing ─────────────────────────────────────────
                # This check runs independently of pool size so region diversity
                # is maintained even when the pool is already at capacity.
                if self.go_interface:
                    missing = self._underrepresented_region_count()
                    if missing > 0:
                        self.logger.info(
                            f"Requesting {missing} extra peers for region balancing"
                        )
                        await self.go_interface.initiate_discovery(missing)
                
                # ── Health check & eviction ──────────────────────────────────
                await self.check_peer_health()
                
                # Throttle to avoid hammering the Go layer; 10 s is a reasonable
                # cadence that allows the pool to stabilise between iterations.
                await asyncio.sleep(10)
                
            except Exception as e:
                self.logger.error(f"Error in maintain_pool: {e}")
                # Back off before retrying to avoid tight error loops.
                await asyncio.sleep(5)
    
    async def check_peer_health(self):
        """Evaluate health of all active peers and evict very high-risk ones.

        For each peer with recent metrics:
        1. Runs batch health inference via the predictor.
        2. Runs batch resource inference and stores the predictions.
        3. Updates latency-based region classifications.
        4. Computes a *churn risk* score that combines availability probability
           and predicted uptime (see formula in the loop body).
        5. Requests replacement discovery for peers with low health (< 50 %).
        6. Disconnects peers whose churn risk exceeds HIGH_CHURN_RISK_THRESHOLD.

        No-ops when ``metrics_history`` or ``predictor`` are not yet injected.
        """
        if not self.metrics_history or not self.predictor:
            return

        # Snapshot recent 5-minute histories for every active peer.
        metrics_histories = {}
        for peer_id in self.active_peers:
            history = self.metrics_history.get_history(peer_id, minutes=5)
            if history:
                metrics_histories[peer_id] = history

        if not metrics_histories:
            # No active peer has recent metrics; clear stale predictions.
            self.health_predictions = {}
            self.churn_risk_scores = {}
            return
        
        # Single forward pass for all peers in one batch (health + resources).
        predictions = self.predictor.predict_batch(metrics_histories)
        resource_preds = self.predictor.predict_resources_batch(metrics_histories)
        churn_risk_scores = {}

        # ── Region classification ────────────────────────────────────────────
        # Derive each peer's region from its average observed latency so the
        # maintain_pool() region balancing loop has up-to-date data.
        for peer_id, history in metrics_histories.items():
            if history:
                try:
                    avg_latency = sum(m.latency_ms for m in history) / len(history)
                    self.peer_regions[peer_id] = self._classify_region(avg_latency)
                except AttributeError:
                    # Metrics objects in tests may be mocks without latency_ms.
                    self.logger.debug(
                        "Skipping region classification for %s: metrics lack latency_ms", peer_id
                    )
        
        # ── Churn risk & eviction ────────────────────────────────────────────
        unhealthy_peers = []
        high_risk_peers = []
        for peer_id, pred in predictions.items():
            # Churn risk formula:
            #   base  = (1 - availability_probability)  ← immediate failure likelihood
            #   bonus = short-uptime penalty; adds up to 0.5 when predicted uptime
            #           is 0 and tapers to 0 at CHURN_RISK_SHORT_UPTIME_MINUTES.
            # The result is clamped to [0.0, 1.0].
            churn_risk = max(
                0.0,
                min(
                    1.0,
                    1.0 - pred.availability_probability
                    + (
                        self.CHURN_RISK_SHORT_UPTIME_MINUTES
                        - min(pred.predicted_uptime_minutes, self.CHURN_RISK_SHORT_UPTIME_MINUTES)
                    )
                    / (2 * self.CHURN_RISK_SHORT_UPTIME_MINUTES),
                ),
            )
            churn_risk_scores[peer_id] = churn_risk

            if pred.availability_probability < 0.5:
                # Log below-threshold peers at WARNING so operators can observe trends.
                self.logger.warning(
                    f"Peer {peer_id} has low health: {pred.availability_probability:.2%}, "
                    f"predicted uptime: {pred.predicted_uptime_minutes:.1f}min, "
                    f"churn risk: {churn_risk:.2%}"
                )
                unhealthy_peers.append(peer_id)
            if churn_risk > self.HIGH_CHURN_RISK_THRESHOLD:
                high_risk_peers.append(peer_id)
        
        # Request replacement peers before disconnecting so the pool doesn't
        # temporarily drop below target_count.
        if unhealthy_peers and self.go_interface:
            await self.go_interface.initiate_discovery(len(unhealthy_peers))
        # Disconnect very high-risk peers after requesting replacements so
        # traffic can migrate to healthier nodes promptly.
        if high_risk_peers and self.go_interface:
            self.logger.warning(
                f"Disconnecting {len(high_risk_peers)} high-risk peers after replacement discovery request"
            )
            for peer_id in high_risk_peers:
                await self.go_interface.disconnect_peer(peer_id)
        # Persist updated predictions so callers get consistent snapshots.
        self.health_predictions = predictions
        self.churn_risk_scores = churn_risk_scores
        self.resource_predictions = resource_preds
    
    def add_peer(self, peer_id: str):
        """Register a peer as active.

        Idempotent – adding the same peer twice has no effect because
        ``active_peers`` is a set.

        Args:
            peer_id: Unique peer identifier string.
        """
        self.active_peers.add(peer_id)
        self.logger.info(f"Added peer {peer_id} to pool (total: {len(self.active_peers)})")
    
    def remove_peer(self, peer_id: str):
        """Remove a peer from the active pool and clean up associated state.

        Safe to call for peers that are not currently in the pool.  Cleans up
        health predictions, churn scores, resource predictions, region mapping,
        and metrics history.

        Args:
            peer_id: Unique peer identifier string.
        """
        if peer_id in self.active_peers:
            self.active_peers.remove(peer_id)
            self.logger.info(f"Removed peer {peer_id} from pool (total: {len(self.active_peers)})")
        
        # Purge all cached state for the departing peer to avoid stale entries
        # influencing future health checks or resource queries.
        if peer_id in self.health_predictions:
            del self.health_predictions[peer_id]
        if peer_id in self.churn_risk_scores:
            del self.churn_risk_scores[peer_id]
        if peer_id in self.resource_predictions:
            del self.resource_predictions[peer_id]
        if peer_id in self.peer_regions:
            del self.peer_regions[peer_id]
        
        # Purge historical metrics so the predictor doesn't see stale data if
        # the same peer ID reconnects later.
        if self.metrics_history:
            self.metrics_history.remove_peer(peer_id)
    
    def get_peer_health(self, peer_id: str) -> NodeHealthPrediction:
        """Return the latest health prediction for *peer_id*, or ``None``."""
        return self.health_predictions.get(peer_id)
    
    def get_all_health_predictions(self) -> Dict[str, NodeHealthPrediction]:
        """Return a shallow copy of all current health predictions."""
        return self.health_predictions.copy()

    def get_all_churn_risk_scores(self) -> Dict[str, float]:
        """Return a shallow copy of all current churn risk scores."""
        return self.churn_risk_scores.copy()

    def get_all_resource_predictions(self) -> Dict[str, ResourceAvailability]:
        """Return a shallow copy of all current resource availability predictions."""
        return self.resource_predictions.copy()

    def get_peers_with_resources(
        self,
        min_cpu_pct: float = 0.0,
        min_memory_mb: float = 0.0,
        min_bandwidth_mbps: float = 0.0,
    ) -> List[ResourceAvailability]:
        """Return peers whose predicted resources meet the specified minimums.

        Useful for routing compute-intensive work only to peers that have
        sufficient spare capacity.  All three thresholds default to 0 so the
        method returns all predicted peers when called with no arguments.

        Args:
            min_cpu_pct: Minimum required spare CPU (0–100 %).  Default 0.
            min_memory_mb: Minimum required free memory in MB.  Default 0.
            min_bandwidth_mbps: Minimum required spare bandwidth in Mbps.  Default 0.

        Returns:
            List of :class:`~ml.bitnet_predictor.ResourceAvailability` entries
            for qualifying peers, sorted descending by ``cpu_available_pct``
            so the best candidates appear first.
        """
        # Filter using all three resource dimensions simultaneously.
        results = [
            ra for ra in self.resource_predictions.values()
            if (
                ra.cpu_available_pct >= min_cpu_pct
                and ra.memory_available_mb >= min_memory_mb
                and ra.bandwidth_available_mbps >= min_bandwidth_mbps
            )
        ]
        # Sort by CPU descending so callers can pick the most capable peer first.
        results.sort(key=lambda ra: ra.cpu_available_pct, reverse=True)
        return results

    # ------------------------------------------------------------------
    # Region balancing helpers
    # ------------------------------------------------------------------

    @staticmethod
    def _classify_region(latency_ms: float) -> str:
        """Map a round-trip latency value to a named region bucket.

        The three buckets are designed around typical network topology:
          - ``local``    RTT < 50 ms  – same data-centre or LAN segment
          - ``regional`` RTT 50–150 ms – nearby city / metro area
          - ``global``   RTT > 150 ms – cross-continent or intercontinental

        Args:
            latency_ms: Average round-trip latency in milliseconds.

        Returns:
            One of ``"local"``, ``"regional"``, or ``"global"``.
        """
        if latency_ms < _REGION_LOCAL_MAX_MS:
            return "local"
        if latency_ms < _REGION_REGIONAL_MAX_MS:
            return "regional"
        return "global"

    def register_peer_region(self, peer_id: str, latency_ms: float):
        """Manually assign a peer to a region based on an externally measured latency.

        This allows callers to seed region information before the first health
        check cycle, for example when a peer is discovered via a bootstrap peer
        whose approximate geographic location is known.

        Args:
            peer_id: The peer to classify.
            latency_ms: Observed RTT in milliseconds.
        """
        self.peer_regions[peer_id] = self._classify_region(latency_ms)

    def get_region_distribution(self) -> Dict[str, int]:
        """Return the count of **active** peers assigned to each region bucket.

        Returns:
            Dict with keys ``"local"``, ``"regional"``, ``"global"`` mapping to
            the number of active peers in each bucket.  Peers without a known
            region are not counted.
        """
        dist: Dict[str, int] = {"local": 0, "regional": 0, "global": 0}
        for peer_id in self.active_peers:
            region = self.peer_regions.get(peer_id)
            if region and region in dist:
                dist[region] += 1
        return dist

    def _underrepresented_region_count(self) -> int:
        """Return how many extra peers should be discovered to rebalance regions.

        For each region bucket the target is::

            max(1, int(len(active_peers) * _TARGET_REGION_FRACTIONS[region]))

        The total shortfall across all under-target buckets is returned so
        :meth:`maintain_pool` can pass it directly to ``initiate_discovery``.

        Returns:
            Total number of extra peers needed; 0 when all regions are
            sufficiently represented or the pool is empty.
        """
        if not self.active_peers:
            # Can't compute fractions with no peers; skip region balancing.
            return 0
        dist = self.get_region_distribution()
        total = len(self.active_peers)
        needed = 0
        for region, fraction in _TARGET_REGION_FRACTIONS.items():
            # At minimum ensure at least 1 peer per region.
            target = max(1, int(total * fraction))
            shortfall = target - dist.get(region, 0)
            if shortfall > 0:
                needed += shortfall
        return needed
    
    def get_current_peer_count(self) -> int:
        """Return the number of currently active peers."""
        return len(self.active_peers)
    
    def set_target_peer_count(self, count: int):
        """Update the desired pool size.

        Takes effect on the next iteration of the maintenance loop.

        Args:
            count: New target peer count (must be ≥ 1).
        """
        self.logger.info(f"Changing target peer count from {self.target_count} to {count}")
        self.target_count = count
