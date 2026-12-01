import { useEffect, useRef, useState, useCallback } from 'react';
import { getAccessToken } from '../api/config';

interface DeployLogChunk {
  type: string;
  chunk_sequence: number;
  log_data: string;
  status: string;
  finished: boolean;
}

interface UseDeployLogsOptions {
  deployId: string | null;
  autoConnect?: boolean;
}

interface UseDeployLogsReturn {
  logs: string;
  isConnected: boolean;
  isFinished: boolean;
  error: string | null;
  connect: () => void;
  disconnect: () => void;
  clear: () => void;
}

export function useDeployLogs({ deployId, autoConnect = false }: UseDeployLogsOptions): UseDeployLogsReturn {
  const [logs, setLogs] = useState<string>('');
  const [isConnected, setIsConnected] = useState<boolean>(false);
  const [isFinished, setIsFinished] = useState<boolean>(false);
  const [error, setError] = useState<string | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const reconnectTimeoutRef = useRef<NodeJS.Timeout | null>(null);
  const isFinishedRef = useRef<boolean>(false);
  const shouldReconnectRef = useRef<boolean>(true);

  // Read backend URL from runtime configuration or fall back to default
  const envBackendUrl = (window as any).ENV?.BACKEND_URL;
  const BACKEND_URL = (envBackendUrl && envBackendUrl !== '__BACKEND_URL__')
    ? envBackendUrl
    : 'http://localhost:8080';

  // Convert HTTP(S) URL to WS(S) URL
  const getWebSocketUrl = useCallback((deployId: string) => {
    const wsProtocol = BACKEND_URL.startsWith('https') ? 'wss' : 'ws';
    const urlWithoutProtocol = BACKEND_URL.replace(/^https?:\/\//, '');
    return `${wsProtocol}://${urlWithoutProtocol}/deploy-logs?deploy-guid=${deployId}`;
  }, [BACKEND_URL]);

  const connect = useCallback(() => {
    if (!deployId) {
      setError('No deploy ID provided');
      return;
    }

    if (wsRef.current?.readyState === WebSocket.OPEN || wsRef.current?.readyState === WebSocket.CONNECTING) {
      return;
    }

    // Enable reconnection for this connection
    shouldReconnectRef.current = true;

    try {
      const wsUrl = getWebSocketUrl(deployId);
      const ws = new WebSocket(wsUrl);

      ws.onopen = async () => {
        console.log('WebSocket connected to deploy logs');
        setIsConnected(true);
        setError(null);

        // Send authentication message
        const token = await getAccessToken();

        if (token) {
          const authMessage = {
            type: 'auth',
            authorization: `Bearer ${token}`,
          };
          ws.send(JSON.stringify(authMessage));
          console.log('Sent auth message to WebSocket');
        } else {
          console.warn('No access token available for WebSocket authentication');
        }
      };

      ws.onmessage = (event) => {
        try {
          const data: DeployLogChunk = JSON.parse(event.data);

          if (data.type === 'chunk' && data.log_data) {
            setLogs((prev) => prev + data.log_data);
          }

          if (data.finished) {
            setIsFinished(true);
            isFinishedRef.current = true;
            shouldReconnectRef.current = false;
            ws.close();
          }
        } catch (err) {
          console.error('Failed to parse WebSocket message:', err);
        }
      };

      ws.onerror = (event) => {
        console.error('WebSocket error:', event);
        setError('WebSocket connection error');
      };

      ws.onclose = () => {
        console.log('WebSocket disconnected from deploy logs');
        setIsConnected(false);

        // If not finished and not manually closed, attempt reconnect
        if (shouldReconnectRef.current && deployId) {
          reconnectTimeoutRef.current = setTimeout(() => {
            console.log('Attempting to reconnect...');
            connect();
          }, 3000);
        }
      };

      wsRef.current = ws;
    } catch (err: any) {
      setError('Failed to connect: ' + err.message);
    }
  }, [deployId, getWebSocketUrl]);

  const disconnect = useCallback(() => {
    shouldReconnectRef.current = false;

    if (reconnectTimeoutRef.current) {
      clearTimeout(reconnectTimeoutRef.current);
      reconnectTimeoutRef.current = null;
    }

    if (wsRef.current) {
      wsRef.current.close();
      wsRef.current = null;
    }

    setIsConnected(false);
  }, []);

  const clear = useCallback(() => {
    setLogs('');
    setIsFinished(false);
    isFinishedRef.current = false;
    setError(null);
  }, []);

  // Auto-connect if enabled
  useEffect(() => {
    if (autoConnect && deployId) {
      connect();
    }

    return () => {
      disconnect();
    };
  }, [deployId, autoConnect]);

  return {
    logs,
    isConnected,
    isFinished,
    error,
    connect,
    disconnect,
    clear,
  };
}
