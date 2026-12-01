import { describe, expect, it } from 'vitest';
import { describeExchangeFailure, isSignInCallback } from './oidcCallback';

describe('isSignInCallback', () => {
  it('recognises the provider sending back a code', () => {
    expect(isSignInCallback({ pathname: '/', search: '?code=abc&state=xyz' })).toBe(true);
  });

  it('recognises the provider sending back an error', () => {
    expect(isSignInCallback({ pathname: '/', search: '?error=access_denied&state=xyz' })).toBe(true);
  });

  it('ignores ordinary query strings', () => {
    expect(isSignInCallback({ pathname: '/', search: '' })).toBe(false);
    expect(isSignInCallback({ pathname: '/', search: '?tab=deploys' })).toBe(false);
  });

  it('ignores other callbacks that carry a code and state, such as the GitHub App installation', () => {
    expect(
      isSignInCallback({ pathname: '/orgs/acme/github/callback', search: '?code=abc&state=xyz&installation_id=1' }),
    ).toBe(false);
  });
});

describe('describeExchangeFailure', () => {
  it('treats a 403 as not invited, with the reason the API gave', () => {
    expect(
      describeExchangeFailure(403, {
        detail: 'no launchbay user has the email a@example.com; ask an administrator to invite you',
      }),
    ).toEqual({
      kind: 'not-invited',
      message: 'no launchbay user has the email a@example.com; ask an administrator to invite you',
    });
  });

  it('treats a 403 without a body as not invited', () => {
    expect(describeExchangeFailure(403, undefined).kind).toBe('not-invited');
  });

  it('treats anything else as a failed sign-in', () => {
    expect(describeExchangeFailure(401, { detail: 'the ID token is not valid' })).toEqual({
      kind: 'failed',
      message: 'the ID token is not valid',
    });
    expect(describeExchangeFailure(500, 'not json').kind).toBe('failed');
  });
});
