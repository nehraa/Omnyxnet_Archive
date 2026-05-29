import React, { useState, useEffect } from 'react';
import { webClient } from '../lib/WebClient';
import { PeerInfo } from '../types/client_protocol';

export const NetworkMonitor: React.FC = () => {
  const [peers, setPeers] = useState<PeerInfo[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const fetchPeers = async () => {
      setLoading(true);
      try {
        const result = await webClient.queryPeers();
        setPeers(result.nodes);
      } catch (err) {
        console.error('Failed to fetch peers:', err);
      }
      setLoading(false);
    };

    fetchPeers();
    const interval = setInterval(fetchPeers, 5000);
    return () => clearInterval(interval);
  }, []);

  if (loading) {
    return <div className="network-monitor loading">Loading network info...</div>;
  }

  return (
    <div className="network-monitor">
      <h2>Network Monitor</h2>
      
      <div className="network-stats">
        <div className="stat">
          <span className="label">Connected Peers</span>
          <span className="value">{peers.length}</span>
        </div>
      </div>

      <div className="peer-list">
        <h3>Available Compute Nodes</h3>
        {peers.length === 0 ? (
          <p className="no-peers">No peers connected. Start a compute node to join the network.</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>Peer ID</th>
                <th>TEE Type</th>
                <th>Memory</th>
                <th>CPU Cores</th>
                <th>Load</th>
                <th>Active Tasks</th>
              </tr>
            </thead>
            <tbody>
              {peers.map(peer => (
                <tr key={peer.peerId}>
                  <td className="peer-id">{peer.peerId.substring(0, 16)}...</td>
                  <td>{peer.capabilities?.supportedTeeTypes?.join(', ') || 'N/A'}</td>
                  <td>{peer.capabilities?.availableMemoryMb || 0} MB</td>
                  <td>{peer.capabilities?.cpuCores || 0}</td>
                  <td>{((peer.capabilities?.currentLoad || 0) * 100).toFixed(1)}%</td>
                  <td>{peer.capabilities?.activeTaskCount || 0}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
};
