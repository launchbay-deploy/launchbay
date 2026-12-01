import { useEffect, useMemo, useRef, useState } from 'react';
import { Check, Search } from 'lucide-react';
import { versionsApi } from '../api/config';
import type { VersionListResponseModel } from '../generated/src/models';
import { Tag } from '../components/UI/Tag';
import { timeAgo } from '../utils/datetime';
import type { VersionTag } from './versionTags';

/**
 * Which version to deploy, as a row of the most recent ones.
 *
 * Almost every deploy is of something published in the last few days, so those
 * are on screen and one click away. The search is for the rest, and says how
 * many there are so that a short row of chips does not read as the whole list.
 */

const RECENT = 5;

interface VersionChooserProps {
  orgId: string;
  appGroupId: string;
  applicationId: string;
  value: VersionListResponseModel | null;
  onChange: (version: VersionListResponseModel) => void;
  /** What each version is, keyed by id: latest, pre-release, live. */
  tags: Map<string, VersionTag[]>;
  disabled?: boolean;
}

export function VersionChooser({
  orgId,
  appGroupId,
  applicationId,
  value,
  onChange,
  tags,
  disabled = false,
}: VersionChooserProps) {
  const [recent, setRecent] = useState<VersionListResponseModel[]>([]);
  const [total, setTotal] = useState(0);
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<VersionListResponseModel[] | null>(null);
  const [searching, setSearching] = useState(false);
  const debounce = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    let cancelled = false;
    versionsApi
      .listVersions({ orgId, appGroupId, applicationId, limit: RECENT })
      .then((page) => {
        if (cancelled) return;
        setRecent(page.data ?? []);
        setTotal(page.pagination?.total ?? (page.data ?? []).length);
      })
      .catch(() => {
        // The chips are a shortcut; the search still reaches every version.
      });
    return () => {
      cancelled = true;
    };
  }, [orgId, appGroupId, applicationId]);

  // Searched on the server rather than filtered here, because the chips are
  // only the newest handful and the version being looked for is by definition
  // not among them.
  useEffect(() => {
    if (debounce.current) clearTimeout(debounce.current);
    if (!query.trim()) {
      setResults(null);
      setSearching(false);
      return;
    }

    setSearching(true);
    debounce.current = setTimeout(() => {
      versionsApi
        .listVersions({ orgId, appGroupId, applicationId, version: query.trim(), limit: 20 })
        .then((page) => setResults(page.data ?? []))
        .catch(() => setResults([]))
        .finally(() => setSearching(false));
    }, 200);

    return () => {
      if (debounce.current) clearTimeout(debounce.current);
    };
  }, [query, orgId, appGroupId, applicationId]);

  // The chosen version stays on screen even when it is neither recent nor a
  // search hit, so that what is about to be deployed is never off the row.
  const shown = useMemo(() => {
    const list = results ?? recent;
    if (!value || list.some((v) => v.id === value.id)) return list;
    return [value, ...list];
  }, [results, recent, value]);

  return (
    <section className="flex flex-col gap-2.5 border-b border-line-soft px-5 pb-4 pt-3.5">
      <div className="flex items-center gap-2">
        <h3 className="font-mono text-ui-2xs uppercase tracking-[0.8px] text-dim-2">
          Version to deploy
        </h3>
        <span className="flex-1" />
        <label className="flex h-[26px] w-[210px] items-center gap-1.5 rounded-ui-lg border border-line bg-panel-2 px-2">
          <Search size={12} className="shrink-0 text-faint-2" aria-hidden />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            disabled={disabled}
            placeholder={total > 0 ? `Search all ${total} versions…` : 'Search versions…'}
            aria-label="Search versions"
            className="w-full bg-transparent text-ui text-ink outline-none placeholder:text-faint-2"
          />
        </label>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {shown.map((version) => {
          const selected = value?.id === version.id;
          return (
            <button
              key={version.id}
              type="button"
              disabled={disabled}
              onClick={() => onChange(version)}
              className={`flex h-[34px] items-center gap-[7px] rounded-ui-lg border px-[11px] transition-colors disabled:cursor-not-allowed ${
                selected
                  ? 'border-accent bg-accent-bg'
                  : 'border-line bg-panel-2 hover:border-faintest-2'
              }`}
            >
              {selected && <Check size={12} className="shrink-0 text-accent" />}
              <span className="font-mono text-ui font-medium text-ink">{version.version}</span>
              <span className="text-ui-xs text-faint-2">{timeAgo(version.created_at)}</span>
              {(tags.get(version.id) ?? []).map((tag) => (
                <Tag key={tag.label} color={tag.color}>
                  {tag.label}
                </Tag>
              ))}
            </button>
          );
        })}

        {shown.length === 0 && (
          <p className="text-ui text-muted">
            {searching ? 'Searching…' : query ? 'No version matches that.' : 'No versions yet.'}
          </p>
        )}
      </div>
    </section>
  );
}
