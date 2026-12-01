import { useEffect, useMemo, useState } from 'react';
import { dimensionGroupsApi } from '../api/config';
import { useOrganization } from '../org/OrganizationContext';

/** Answers the color of one dimension value, or undefined for the neutral swatch. */
export type ColorOf = (dimension: string, value: string) => string | undefined;

/** A lookup over a dimension group's value colors, as ValueChip wants them. */
export function valueColorLookup(colors: Record<string, Record<string, string>> | undefined): ColorOf {
  return (dimension, value) => colors?.[dimension]?.[value];
}

/**
 * The color of each dimension value in a dimension group.
 *
 * Colors live on the dimension group rather than on the application, so
 * anything that draws a deploy target has to fetch the group to draw it
 * correctly. Returns a lookup that answers undefined until the group has
 * loaded, which ValueChip renders as the neutral swatch rather than as nothing.
 *
 * Inside an application route, prefer the colorOf that useApplication already
 * provides: the application context fetches the group once for every tab.
 */
export function useValueColors(dimensionGroupId: string | undefined): ColorOf {
  const { orgId } = useOrganization();
  const [colors, setColors] = useState<Record<string, Record<string, string>>>({});

  useEffect(() => {
    if (!orgId || !dimensionGroupId) {
      setColors({});
      return;
    }
    let cancelled = false;

    dimensionGroupsApi
      .getDimensionGroup({ orgId, dimensionGroupId })
      .then((group) => {
        if (!cancelled) setColors(group.config?.value_colors ?? {});
      })
      .catch(() => {
        // A missing color is a neutral chip, not an error worth showing: the
        // page around it is about deploys, not about how they are painted.
      });

    return () => {
      cancelled = true;
    };
  }, [orgId, dimensionGroupId]);

  return useMemo(() => valueColorLookup(colors), [colors]);
}
