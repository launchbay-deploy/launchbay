import { describe, expect, it } from 'vitest';
import type { DeploymentItemResponseModel } from '../../generated/src/models';
import { signalFor } from './applicationSignal';

const deploy = (
  status: string,
  dimensions: Record<string, string>,
  daysAgo: number,
): DeploymentItemResponseModel =>
  ({
    status,
    dimensions,
    version: '1.0.0',
    created_at: new Date(Date.UTC(2026, 8, 14 - daysAgo)),
  }) as DeploymentItemResponseModel;

describe('signalFor', () => {
  it('reports failed when the newest deploy to a target failed', () => {
    expect(
      signalFor([deploy('failure', { environment: 'prod' }, 1), deploy('success', { environment: 'prod' }, 5)]),
    ).toBe('failed');
  });

  it('reports ok when a target recovered', () => {
    expect(
      signalFor([deploy('success', { environment: 'prod' }, 1), deploy('failure', { environment: 'prod' }, 5)]),
    ).toBe('ok');
  });

  it('reports failed when any one target is failing', () => {
    expect(
      signalFor([deploy('success', { environment: 'prod' }, 1), deploy('failure', { environment: 'staging' }, 1)]),
    ).toBe('failed');
  });

  it('says nothing about an application that has never deployed', () => {
    expect(signalFor([])).toBeUndefined();
  });

  // A deploy keeps the dimensions it ran with, so a dimension group that has
  // changed since leaves deploys against targets that no longer exist. Nothing
  // can deploy there again and nothing can supersede what is there, so holding
  // the application to it would paint it red forever.
  it('ignores a failed deploy to a combination the dimension group no longer permits', () => {
    const deploys = [
      deploy('success', { environment: 'staging' }, 1),
      deploy('success', { environment: 'prod' }, 5),
      deploy('failure', { environment: 'staging', provider: 'azure' }, 120),
    ];

    expect(signalFor(deploys)).toBe('failed');
    expect(signalFor(deploys, [{ environment: 'staging', provider: 'azure' }])).toBe('ok');
  });

  it('still reports failed when an invalid combination is named but a live target is failing', () => {
    const deploys = [
      deploy('failure', { environment: 'prod' }, 1),
      deploy('failure', { environment: 'staging', provider: 'azure' }, 120),
    ];

    expect(signalFor(deploys, [{ environment: 'staging', provider: 'azure' }])).toBe('failed');
  });

  it('says nothing when every combination an application deployed to is invalid', () => {
    const deploys = [deploy('failure', { environment: 'staging', provider: 'azure' }, 120)];

    expect(signalFor(deploys, [{ environment: 'staging', provider: 'azure' }])).toBeUndefined();
  });

  it('matches an invalid combination whatever order its dimensions are written in', () => {
    const deploys = [deploy('failure', { provider: 'azure', environment: 'staging' }, 120)];

    expect(signalFor(deploys, [{ environment: 'staging', provider: 'azure' }])).toBeUndefined();
  });
});
