import { describe, expect, it } from 'vitest';
import { deployLogSource, deployLogText } from './deployLog';

/**
 * A Live Deploy's log is followed over the websocket; a finished deploy has its
 * whole log read once over REST, with nothing to click.
 */

describe('deployLogSource', () => {
  it.each(['pending', 'accepted', 'running', 'cancelling'] as const)('streams a %s deploy', (status) => {
    expect(deployLogSource(status)).toBe('stream');
  });

  it.each(['success', 'failure', 'cancelled'] as const)('fetches a %s deploy', (status) => {
    expect(deployLogSource(status)).toBe('fetch');
  });
});

describe('deployLogText', () => {
  it('writes each line the way the websocket streams it', () => {
    const text = deployLogText([
      { line: 'cloning', timestamp: new Date('2026-09-29T10:00:00Z') },
      { line: 'done', timestamp: new Date('2026-09-29T10:00:07Z'), step_id: 's1' },
    ]);
    expect(text).toBe('[2026-09-29T10:00:00Z] cloning\n[2026-09-29T10:00:07Z] done\n');
  });

  it('is empty for a deploy that wrote nothing', () => {
    expect(deployLogText([])).toBe('');
    expect(deployLogText(null)).toBe('');
  });
});
