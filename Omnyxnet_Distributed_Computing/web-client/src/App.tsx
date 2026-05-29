import React, { useState, useEffect } from 'react';
import { webClient } from './lib/WebClient';
import { TaskSubmissionForm } from './components/TaskSubmissionForm';
import { TaskDashboard } from './components/TaskDashboard';
import { NetworkMonitor } from './components/NetworkMonitor';

type Tab = 'submit' | 'tasks' | 'network';

export const App: React.FC = () => {
  const [connected, setConnected] = useState(false);
  const [activeTab, setActiveTab] = useState<Tab>('submit');
  const [myTaskIds, setMyTaskIds] = useState<string[]>([]);
  const [peerId, setPeerId] = useState<string | null>(null);

  useEffect(() => {
    const connect = async () => {
      try {
        await webClient.connect();
        setConnected(true);
        setPeerId(webClient.getPeerId());
      } catch (err) {
        console.error('Failed to connect:', err);
      }
    };
    connect();

    return () => {
      webClient.disconnect();
    };
  }, []);

  const handleTaskSubmitted = (taskId: string) => {
    setMyTaskIds([...myTaskIds, taskId]);
    setActiveTab('tasks');
  };

  return (
    <div className="app">
      <header>
        <h1>Omnyxnet Distributed Computing</h1>
        <div className="connection-status">
          {connected ? (
            <span className="status connected">Connected</span>
          ) : (
            <span className="status disconnected">Disconnected</span>
          )}
          {peerId && <span className="peer-id">Peer ID: {peerId.substring(0, 8)}...</span>}
        </div>
      </header>

      <nav>
        <button 
          className={activeTab === 'submit' ? 'active' : ''} 
          onClick={() => setActiveTab('submit')}
        >
          Submit Task
        </button>
        <button 
          className={activeTab === 'tasks' ? 'active' : ''} 
          onClick={() => setActiveTab('tasks')}
        >
          My Tasks
        </button>
        <button 
          className={activeTab === 'network' ? 'active' : ''} 
          onClick={() => setActiveTab('network')}
        >
          Network
        </button>
      </nav>

      <main>
        {activeTab === 'submit' && (
          <TaskSubmissionForm onTaskSubmitted={handleTaskSubmitted} />
        )}
        {activeTab === 'tasks' && (
          <TaskDashboard taskIds={myTaskIds} />
        )}
        {activeTab === 'network' && (
          <NetworkMonitor />
        )}
      </main>

      <footer>
        <p>Distributed Mist Computing Framework - Secure TEE-based Computation</p>
      </footer>
    </div>
  );
};

export default App;
