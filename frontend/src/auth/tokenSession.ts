// The launchbay session: the access and refresh tokens the API issues, however
// the person signed in. Password sign-in gets them from /auth/login, OIDC
// sign-in from /auth/exchange; from then on both are the same session.

export interface LaunchbayTokens {
  accessToken: string;
  refreshToken: string;
  /** Epoch milliseconds. */
  expiresAt: number;
}

/** The shape of the API's login, exchange and refresh responses. */
export interface TokenResponse {
  access_token: string;
  refresh_token: string;
  expires_in: number;
}

export interface TokenStorage {
  read(): LaunchbayTokens | null;
  write(tokens: LaunchbayTokens | null): void;
}

// Refresh slightly before expiry so a request never leaves with a token that
// dies in flight.
const REFRESH_SKEW_MS = 60_000;

export class TokenSession {
  private tokens: LaunchbayTokens | null;
  private pendingRefresh: Promise<LaunchbayTokens> | null = null;
  private listeners = new Set<(signedIn: boolean) => void>();
  private readonly storage: TokenStorage;
  private readonly refresh: (refreshToken: string) => Promise<TokenResponse>;
  private readonly isRefusal: (error: unknown) => boolean;
  private readonly now: () => number;

  constructor(options: {
    storage: TokenStorage;
    /** Exchanges a refresh token for new tokens; must not itself need a token. */
    refresh: (refreshToken: string) => Promise<TokenResponse>;
    /**
     * Whether a failed refresh means the API refused the refresh token, which
     * ends the session. Anything else, such as the network dropping, keeps it
     * for the next attempt. Every failure counts as a refusal by default.
     */
    isRefusal?: (error: unknown) => boolean;
    now?: () => number;
  }) {
    this.storage = options.storage;
    this.refresh = options.refresh;
    this.isRefusal = options.isRefusal ?? (() => true);
    this.now = options.now ?? Date.now;
    this.tokens = this.storage.read();
  }

  get isSignedIn(): boolean {
    return this.tokens !== null;
  }

  /**
   * A currently-valid access token, refreshing first when it is about to
   * expire. Callers that ask while a refresh is running share it. A refused
   * refresh ends the session; one that fails for another reason does not.
   */
  async getToken(): Promise<string> {
    const current = this.tokens;
    if (!current) throw new Error('not signed in');
    if (this.now() < current.expiresAt - REFRESH_SKEW_MS) {
      return current.accessToken;
    }

    if (!this.pendingRefresh) {
      this.pendingRefresh = this.refresh(current.refreshToken)
        .then((response) => {
          const next = this.fromResponse(response);
          this.set(next);
          return next;
        })
        .catch((error) => {
          if (this.isRefusal(error)) this.set(null);
          throw error;
        })
        .finally(() => {
          this.pendingRefresh = null;
        });
    }
    return (await this.pendingRefresh).accessToken;
  }

  signIn(response: TokenResponse): void {
    this.set(this.fromResponse(response));
  }

  signOut(): void {
    this.set(null);
  }

  /** Calls listener whenever the session starts or ends. Returns an unsubscribe. */
  subscribe(listener: (signedIn: boolean) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private fromResponse(response: TokenResponse): LaunchbayTokens {
    return {
      accessToken: response.access_token,
      refreshToken: response.refresh_token,
      expiresAt: this.now() + response.expires_in * 1000,
    };
  }

  private set(tokens: LaunchbayTokens | null) {
    const wasSignedIn = this.isSignedIn;
    this.tokens = tokens;
    this.storage.write(tokens);
    if (wasSignedIn !== this.isSignedIn) {
      this.listeners.forEach((listener) => listener(this.isSignedIn));
    }
  }
}

/** Keeps the session in localStorage so it survives a reload. */
export function localTokenStorage(key: string): TokenStorage {
  return {
    read() {
      try {
        const raw = localStorage.getItem(key);
        if (!raw) return null;
        const parsed = JSON.parse(raw) as LaunchbayTokens;
        if (!parsed.accessToken || !parsed.refreshToken) return null;
        return parsed;
      } catch {
        // Unparseable or storage unavailable (private mode, blocked site data).
        return null;
      }
    },
    write(tokens) {
      try {
        if (tokens) localStorage.setItem(key, JSON.stringify(tokens));
        else localStorage.removeItem(key);
      } catch {
        // Non-fatal: the session still works, it just will not survive a reload.
      }
    },
  };
}
