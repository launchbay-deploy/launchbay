import { describe, expect, it } from 'vitest';
import { clipLineLabel, LINE_LABEL_MAX } from './releaseTreeLabel';

describe('clipLineLabel', () => {
  it('leaves a label that fits as it is', () => {
    expect(clipLineLabel('1.0.492-feat-checkout.12')).toBe('1.0.492-feat-checkout.12');
    const exact = '1.0.492-feat-checkout-flow.123';
    expect(exact).toHaveLength(LINE_LABEL_MAX);
    expect(clipLineLabel(exact)).toBe(exact);
  });

  it('clips a long one in the middle, keeping the release core, the start of the line name and the build number', () => {
    const clipped = clipLineLabel('1.0.486-feat-checkout-with-a-very-long-branch-name.14');

    expect(clipped).toBe('1.0.486-feat-checkout-with-…14');
    expect(clipped).toHaveLength(LINE_LABEL_MAX);
  });

  it('keeps several trailing numeric identifiers', () => {
    expect(clipLineLabel('2.3.0-fix-login-redirect-loop-on-expired-session.2.7')).toBe('2.3.0-fix-login-redirect-l…2.7');
  });

  it('keeps the last characters when there is no build number', () => {
    const clipped = clipLineLabel('2.3.0-fix-login-redirect-loop-on-expired-session');

    expect(clipped).toBe('2.3.0-fix-login-redire…session');
    expect(clipped).toHaveLength(LINE_LABEL_MAX);
  });

  it('caps a very long tail', () => {
    const clipped = clipLineLabel('1.0.0-rc.12345678901234567890123456789');

    expect(clipped).toHaveLength(LINE_LABEL_MAX);
    expect(clipped.startsWith('1.0.0-rc.')).toBe(true);
    expect(clipped.endsWith('456789')).toBe(true);
  });
});
