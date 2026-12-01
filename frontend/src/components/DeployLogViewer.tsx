import { useEffect, useRef, useState } from 'react';
import { deploysApi } from '../api/config';
import { deployLogText, type DeployLogSource } from '../app/deployLog';
import { useDeployLogs } from '../hooks/useDeployLogs';
import { useScrollLock } from '../hooks/useScrollLock';

// The most lines get-deploy-logs returns in one read (MaxDeployLogTail).
const API_MAX_LOG_LINES = 10000;

interface DeployLogViewerProps {
  orgId: string;
  appGroupId: string;
  applicationId: string;
  deployId: string;
  source: DeployLogSource;
  /** Called when the websocket says the deploy it was streaming has ended. */
  onStreamFinished?: () => void;
}

/**
 * A deploy's log. A Live Deploy's log streams over the websocket. A finished
 * deploy's log is read once over REST; that includes a deploy that finishes
 * while it is being watched, so the page ends up with the whole log, not whatever
 * the stream happened to deliver. The streamed text stays up until the read
 * lands.
 */
export default function DeployLogViewer({
  orgId,
  appGroupId,
  applicationId,
  deployId,
  source,
  onStreamFinished,
}: DeployLogViewerProps) {
  const live = source === 'stream';
  const stream = useDeployLogs({ deployId, autoConnect: live });
  const [fetched, setFetched] = useState<{ text: string; truncated: boolean } | null>(null);
  const [fetchError, setFetchError] = useState<string | null>(null);

  useEffect(() => {
    if (live) return;
    let current = true;
    deploysApi
      .getDeployLogs({ orgId, appGroupId, applicationId, deployId, tail: API_MAX_LOG_LINES })
      .then((response) => {
        if (current) setFetched({ text: deployLogText(response.lines), truncated: response.truncated });
      })
      .catch((err: any) => {
        if (current) setFetchError('Failed to load the log: ' + err.message);
      });
    return () => {
      current = false;
    };
  }, [live, orgId, appGroupId, applicationId, deployId]);

  useEffect(() => {
    if (stream.isFinished) onStreamFinished?.();
  }, [stream.isFinished]);

  const logs = fetched?.text ?? stream.logs;
  const error = live ? stream.error : fetchError;
  const logContainerRef = useRef<HTMLDivElement>(null);
  const [autoScroll, setAutoScroll] = useState(true);
  const [isMaximized, setIsMaximized] = useState(false);
  useScrollLock(isMaximized);

  // Auto-scroll to bottom when new logs arrive (if autoScroll is enabled)
  useEffect(() => {
    // Scroll the log box itself: scrollIntoView would scroll the document as
    // well wherever the page is taller than the viewport.
    if (autoScroll && logContainerRef.current) {
      logContainerRef.current.scrollTo({ top: logContainerRef.current.scrollHeight });
    }
  }, [logs, autoScroll]);

  // Detect if user scrolled up manually
  const handleScroll = () => {
    if (!logContainerRef.current) return;

    const { scrollTop, scrollHeight, clientHeight } = logContainerRef.current;
    const isAtBottom = scrollHeight - scrollTop - clientHeight < 50;
    setAutoScroll(isAtBottom);
  };

  const containerClasses = isMaximized
    ? 'fixed inset-4 z-50 border border-line rounded-panel bg-panel shadow-menu flex flex-col'
    : 'border border-line rounded-panel bg-panel h-full flex flex-col';

  const logHeightClass = 'flex-1 min-h-0';

  return (
    <>
      {/* Backdrop when maximized */}
      {isMaximized && (
        <div
          className="fixed inset-0 bg-black bg-opacity-50 z-40"
          onClick={() => setIsMaximized(false)}
        />
      )}

      <div className={containerClasses}>
      {/* Header */}
      <div className="bg-head px-4 py-2 flex items-center justify-between border-b border-line min-h-[3rem]">
        <div className="flex items-center gap-3 flex-shrink-0">
          <h3 className="text-ui font-semibold text-ink">Deploy Logs</h3>
          <div className="flex items-center gap-2">
            {live && stream.isConnected && !stream.isFinished && (
              <span className="flex items-center gap-1.5 text-ui-sm text-ok">
                <span className="w-2 h-2 bg-ok rounded-full animate-pulse"></span>
                Streaming
              </span>
            )}
            {(!live || stream.isFinished) && (
              <span className="flex items-center gap-1.5 text-ui-sm text-muted">
                <span className="w-2 h-2 bg-faint rounded-full"></span>
                Finished
              </span>
            )}
            {live && !stream.isConnected && !stream.isFinished && (
              <span className="flex items-center gap-1.5 text-ui-sm text-muted">
                <span className="w-2 h-2 bg-faint rounded-full"></span>
                Disconnected
              </span>
            )}
            {fetched?.truncated && (
              <span className="text-ui-sm text-muted">Last {API_MAX_LOG_LINES.toLocaleString()} lines</span>
            )}
          </div>
        </div>

        <div className="flex items-center gap-2 flex-wrap justify-end">
          {!autoScroll && (
            <button
              onClick={() => {
                setAutoScroll(true);
                if (logContainerRef.current) {
                  logContainerRef.current.scrollTo({ top: logContainerRef.current.scrollHeight, behavior: 'smooth' });
                }
              }}
              className="text-ui-sm px-2 py-1 bg-info-bg text-info-text border border-info-border hover:brightness-95 rounded whitespace-nowrap"
            >
              Jump to Bottom
            </button>
          )}
          {live && !stream.isConnected && !stream.isFinished && (
            <button
              onClick={stream.connect}
              className="text-ui-sm px-3 py-1 bg-ok-bg text-ok-text border border-ok-border hover:brightness-95 rounded whitespace-nowrap"
            >
              Connect
            </button>
          )}
          {live && stream.isConnected && (
            <button
              onClick={stream.disconnect}
              className="text-ui-sm px-3 py-1 bg-err-bg text-err-text border border-err-border hover:brightness-95 rounded whitespace-nowrap"
            >
              Disconnect
            </button>
          )}
          {live && (
            <button
              onClick={stream.clear}
              className="text-ui-sm px-3 py-1 bg-panel-2 border border-line hover:bg-hover text-dim rounded whitespace-nowrap"
            >
              Clear
            </button>
          )}
          {live && <div className="border-l border-line h-6 mx-1"></div>}
          <button
            onClick={() => setIsMaximized(!isMaximized)}
            className="p-1.5 bg-panel-2 border border-line hover:bg-hover text-dim rounded flex items-center justify-center flex-shrink-0"
            title={isMaximized ? 'Minimize' : 'Maximize'}
            aria-label={isMaximized ? 'Minimize' : 'Maximize'}
          >
            {isMaximized ? (
              <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
              </svg>
            ) : (
              <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 8V4m0 0h4M4 4l5 5m11-1V4m0 0h-4m4 0l-5 5M4 16v4m0 0h4m-4 0l5-5m11 5l-5-5m5 5v-4m0 4h-4" />
              </svg>
            )}
          </button>
        </div>
      </div>

      {/* Error Message */}
      {error && (
        <div className="bg-err-bg border-b border-err-border px-4 py-2">
          <p className="text-ui text-err-text">{error}</p>
        </div>
      )}

      {/* Log Output */}
      <div
        ref={logContainerRef}
        onScroll={handleScroll}
        className={`${logHeightClass} overflow-y-auto font-mono text-ui-sm text-ink bg-panel-2 p-4`}
        style={{ lineHeight: '1.5' }}
      >
        {logs ? (
          <pre className="whitespace-pre-wrap break-words">{logs}</pre>
        ) : (
          <div className="text-muted text-center mt-8">
            {live ? 'Waiting for logs...' : fetched ? 'This deploy wrote no log output' : error ? '' : 'Loading log...'}
          </div>
        )}
      </div>
    </div>
    </>
  );
}
