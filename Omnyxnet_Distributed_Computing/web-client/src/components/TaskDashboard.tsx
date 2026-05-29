import React, { useState, useEffect } from 'react';
import { webClient } from '../lib/WebClient';
import { TaskStatus } from '../types/client_protocol';

interface TaskDashboardProps {
  taskIds: string[];
}

export const TaskDashboard: React.FC<TaskDashboardProps> = ({ taskIds }) => {
  const [tasks, setTasks] = useState<Map<string, TaskStatus>>(new Map());
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const fetchTasks = async () => {
      setLoading(true);
      const taskMap = new Map<string, TaskStatus>();
      
      for (const taskId of taskIds) {
        try {
          const status = await webClient.getTaskStatus(taskId);
          taskMap.set(taskId, status);
        } catch (err) {
          console.error(`Failed to fetch task ${taskId}:`, err);
        }
      }
      
      setTasks(taskMap);
      setLoading(false);
    };

    if (taskIds.length > 0) {
      fetchTasks();
      // Poll for updates
      const interval = setInterval(fetchTasks, 2000);
      return () => clearInterval(interval);
    } else {
      setLoading(false);
    }
  }, [taskIds]);

  const getStatusColor = (status: string): string => {
    switch (status) {
      case 'pending': return '#f39c12';
      case 'running': return '#3498db';
      case 'completed': return '#27ae60';
      case 'failed': return '#e74c3c';
      case 'cancelled': return '#95a5a6';
      default: return '#7f8c8d';
    }
  };

  if (loading) {
    return <div className="task-dashboard loading">Loading tasks...</div>;
  }

  if (taskIds.length === 0) {
    return (
      <div className="task-dashboard empty">
        <h2>My Tasks</h2>
        <p>No tasks submitted yet. Go to Submit Task to create one.</p>
      </div>
    );
  }

  return (
    <div className="task-dashboard">
      <h2>My Tasks</h2>
      <div className="task-list">
        {Array.from(tasks.entries()).map(([taskId, status]) => (
          <div key={taskId} className="task-item">
            <div className="task-header">
              <span className="task-id">{taskId.substring(0, 16)}...</span>
              <span 
                className="task-status" 
                style={{ backgroundColor: getStatusColor(status.status) }}
              >
                {status.status}
              </span>
            </div>
            
            {status.status === 'running' && (
              <div className="task-progress">
                <div 
                  className="progress-bar" 
                  style={{ width: `${status.progress}%` }}
                />
              </div>
            )}
            
            {status.errorMessage && (
              <div className="task-error">{status.errorMessage}</div>
            )}
            
            <div className="task-meta">
              {status.completedAt && (
                <span>Completed: {new Date(status.completedAt).toLocaleString()}</span>
              )}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
};
