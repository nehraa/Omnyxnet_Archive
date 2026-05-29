import React, { useState, useCallback } from 'react';
import { useDropzone } from 'react-dropzone';
import { webClient } from '../lib/WebClient';
import { TaskSubmission, TeeType } from '../types/client_protocol';

interface TaskSubmissionFormProps {
  onTaskSubmitted: (taskId: string) => void;
}

export const TaskSubmissionForm: React.FC<TaskSubmissionFormProps> = ({ onTaskSubmitted }) => {
  const [wasmModule, setWasmModule] = useState<Uint8Array | null>(null);
  const [inputData, setInputData] = useState<Uint8Array | null>(null);
  const [maxMemoryMb, setMaxMemoryMb] = useState(512);
  const [maxExecutionTimeMs, setMaxExecutionTimeMs] = useState(30000);
  const [requiredTeeType, setRequiredTeeType] = useState<TeeType>('any');
  const [priority, setPriority] = useState(128);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onDropWasm = useCallback((acceptedFiles: File[]) => {
    const file = acceptedFiles[0];
    if (file) {
      const reader = new FileReader();
      reader.onload = () => {
        const arrayBuffer = reader.result as ArrayBuffer;
        setWasmModule(new Uint8Array(arrayBuffer));
      };
      reader.readAsArrayBuffer(file);
    }
  }, []);

  const onDropInput = useCallback((acceptedFiles: File[]) => {
    const file = acceptedFiles[0];
    if (file) {
      const reader = new FileReader();
      reader.onload = () => {
        const arrayBuffer = reader.result as ArrayBuffer;
        setInputData(new Uint8Array(arrayBuffer));
      };
      reader.readAsArrayBuffer(file);
    }
  }, []);

  const { getRootProps: getWasmRootProps, getInputProps: getWasmInputProps } = useDropzone({
    onDrop: onDropWasm,
    accept: { 'application/wasm': ['.wasm'] },
    maxFiles: 1
  });

  const { getRootProps: getInputRootProps, getInputProps: getInputInputProps } = useDropzone({
    onDrop: onDropInput,
    maxFiles: 1
  });

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    if (!wasmModule) {
      setError('WASM module is required');
      return;
    }

    if (!inputData) {
      setError('Input data is required');
      return;
    }

    setIsSubmitting(true);

    try {
      const task: TaskSubmission = {
        wasmModule,
        inputData,
        resourceRequirements: {
          maxMemoryMb,
          maxExecutionTimeMs,
          requiredTeeType,
          priority
        }
      };

      const taskId = await webClient.submitTask(task);
      onTaskSubmitted(taskId);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to submit task');
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div className="task-submission-form">
      <h2>Submit New Task</h2>
      <form onSubmit={handleSubmit}>
        <div className="form-group">
          <label>WASM Module</label>
          <div {...getWasmRootProps()} className="dropzone">
            <input {...getWasmInputProps()} />
            {wasmModule ? (
              <p>WASM module loaded ({wasmModule.length} bytes)</p>
            ) : (
              <p>Drag and drop a WASM file, or click to select</p>
            )}
          </div>
        </div>

        <div className="form-group">
          <label>Input Data</label>
          <div {...getInputRootProps()} className="dropzone">
            <input {...getInputInputProps()} />
            {inputData ? (
              <p>Input data loaded ({inputData.length} bytes)</p>
            ) : (
              <p>Drag and drop an input file, or click to select</p>
            )}
          </div>
        </div>

        <div className="form-group">
          <label>Max Memory (MB)</label>
          <input
            type="number"
            value={maxMemoryMb}
            onChange={(e) => setMaxMemoryMb(Number(e.target.value))}
            min={64}
            max={8192}
          />
        </div>

        <div className="form-group">
          <label>Max Execution Time (ms)</label>
          <input
            type="number"
            value={maxExecutionTimeMs}
            onChange={(e) => setMaxExecutionTimeMs(Number(e.target.value))}
            min={1000}
            max={300000}
          />
        </div>

        <div className="form-group">
          <label>Required TEE Type</label>
          <select value={requiredTeeType} onChange={(e) => setRequiredTeeType(e.target.value as TeeType)}>
            <option value="any">Any</option>
            <option value="intel_sgx">Intel SGX</option>
            <option value="amd_sev_snp">AMD SEV-SNP</option>
          </select>
        </div>

        <div className="form-group">
          <label>Priority</label>
          <input
            type="range"
            value={priority}
            onChange={(e) => setPriority(Number(e.target.value))}
            min={0}
            max={255}
          />
          <span>{priority}</span>
        </div>

        {error && <div className="error">{error}</div>}

        <button type="submit" disabled={isSubmitting}>
          {isSubmitting ? 'Submitting...' : 'Submit Task'}
        </button>
      </form>
    </div>
  );
};
