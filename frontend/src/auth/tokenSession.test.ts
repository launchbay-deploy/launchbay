import { describe, expect, it, vi } from 'vitest';
import { TokenSession, type LaunchbayTokens, type TokenStorage } from './tokenSession';

function memoryStorage(initial: LaunchbayTokens | null = null): TokenStorage & { value: LaunchbayTokens | null } {
  return {
    value: initial,
    read() {
      return this.value;
    },
    write(tokens) {
      this.value = tokens;
    },
  };
}

const NOW = 1_000_000;

function tokens(overrides: Partial<LaunchbayTokens> = {}): LaunchbayTokens {
  return { accessToken: 'access-1', refreshToken: 'refresh-1', expiresAt: NOW + 3_600_000, ...overrides };
}

function refreshed(n: number) {
  return { access_token: `access-${n}`, refresh_token: `refresh-${n}`, expires_in: 3600, token_type: 'Bearer' };
}

describe('TokenSession', () => {
  it('restores tokens from storage', () => {
    const session = new TokenSession({ storage: memoryStorage(tokens()), refresh: vi.fn(), now: () => NOW });
    expect(session.isSignedIn).toBe(true);
  });

  it('refuses a token when nobody is signed in', async () => {
    const session = new TokenSession({ storage: memoryStorage(), refresh: vi.fn(), now: () => NOW });
    expect(session.isSignedIn).toBe(false);
    await expect(session.getToken()).rejects.toThrow('not signed in');
  });

  it('hands out a fresh access token without refreshing', async () => {
    const refresh = vi.fn();
    const session = new TokenSession({ storage: memoryStorage(tokens()), refresh, now: () => NOW });

    await expect(session.getToken()).resolves.toBe('access-1');
    expect(refresh).not.toHaveBeenCalled();
  });

  it('refreshes an access token that is about to expire, and keeps the new tokens', async () => {
    const storage = memoryStorage(tokens({ expiresAt: NOW + 30_000 }));
    const refresh = vi.fn().mockResolvedValue(refreshed(2));
    const session = new TokenSession({ storage, refresh, now: () => NOW });

    await expect(session.getToken()).resolves.toBe('access-2');
    expect(refresh).toHaveBeenCalledWith('refresh-1');
    expect(storage.value).toEqual({ accessToken: 'access-2', refreshToken: 'refresh-2', expiresAt: NOW + 3_600_000 });
  });

  it('refreshes once for callers that ask at the same time', async () => {
    const refresh = vi.fn().mockResolvedValue(refreshed(2));
    const session = new TokenSession({
      storage: memoryStorage(tokens({ expiresAt: NOW - 1 })),
      refresh,
      now: () => NOW,
    });

    const all = await Promise.all([session.getToken(), session.getToken(), session.getToken()]);
    expect(all).toEqual(['access-2', 'access-2', 'access-2']);
    expect(refresh).toHaveBeenCalledTimes(1);
  });

  it('signs out when the refresh is refused, rather than retrying it forever', async () => {
    const storage = memoryStorage(tokens({ expiresAt: NOW - 1 }));
    const listener = vi.fn();
    const session = new TokenSession({
      storage,
      refresh: vi.fn().mockRejectedValue(new Error('401')),
      now: () => NOW,
    });
    session.subscribe(listener);

    await expect(session.getToken()).rejects.toThrow();
    expect(session.isSignedIn).toBe(false);
    expect(storage.value).toBeNull();
    expect(listener).toHaveBeenCalledWith(false);
  });

  it('keeps the session when the refresh fails for a reason other than being refused', async () => {
    const storage = memoryStorage(tokens({ expiresAt: NOW - 1 }));
    const session = new TokenSession({
      storage,
      refresh: vi.fn().mockRejectedValue(new TypeError('Failed to fetch')),
      isRefusal: (error) => !(error instanceof TypeError),
      now: () => NOW,
    });

    await expect(session.getToken()).rejects.toThrow('Failed to fetch');
    expect(session.isSignedIn).toBe(true);
    expect(storage.value?.refreshToken).toBe('refresh-1');
  });

  it('signs in from a token response and tells subscribers', () => {
    const storage = memoryStorage();
    const listener = vi.fn();
    const session = new TokenSession({ storage, refresh: vi.fn(), now: () => NOW });
    session.subscribe(listener);

    session.signIn(refreshed(7));

    expect(session.isSignedIn).toBe(true);
    expect(storage.value?.accessToken).toBe('access-7');
    expect(listener).toHaveBeenCalledWith(true);
  });

  it('signs out', () => {
    const storage = memoryStorage(tokens());
    const session = new TokenSession({ storage, refresh: vi.fn(), now: () => NOW });

    session.signOut();

    expect(session.isSignedIn).toBe(false);
    expect(storage.value).toBeNull();
  });

  it('stops notifying after unsubscribing', () => {
    const listener = vi.fn();
    const session = new TokenSession({ storage: memoryStorage(), refresh: vi.fn(), now: () => NOW });
    const unsubscribe = session.subscribe(listener);
    unsubscribe();

    session.signIn(refreshed(1));
    expect(listener).not.toHaveBeenCalled();
  });
});
