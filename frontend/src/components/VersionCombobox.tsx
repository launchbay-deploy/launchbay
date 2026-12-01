import { useState, useEffect, useRef } from 'react';
import { Tag } from './UI/Tag';
import type { VersionTag } from '../app/versionTags';
import { timeAgo } from '../utils/datetime';
import { versionsApi } from '../api/config';
import type { VersionListResponseModel } from '../generated/src/models';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { formatDate, formatDateTime } from '../utils/datetime';

interface VersionComboboxProps {
  /**
   * What each version is, keyed by id: latest, pre-release, live. Supplied by
   * the caller because it depends on what is deployed, which the combobox has
   * no reason to know. See app/versionTags.ts.
   */
  tags?: Map<string, VersionTag[]>;
  orgId: string;
  appGroupId: string;
  applicationId: string;
  value: VersionListResponseModel | null;
  onChange: (version: VersionListResponseModel | null) => void;
  disabled?: boolean;
}

const RECENT_COUNT = 5;

export default function VersionCombobox({
  tags,
  orgId,
  appGroupId,
  applicationId,
  value,
  onChange,
  disabled = false,
}: VersionComboboxProps) {
  const { settings } = useUserSettings();
  const [query, setQuery] = useState('');
  const [recentVersions, setRecentVersions] = useState<VersionListResponseModel[]>([]);
  const [searchResults, setSearchResults] = useState<VersionListResponseModel[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [initialLoading, setInitialLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const debounceRef = useRef<NodeJS.Timeout | null>(null);

  useEffect(() => {
    loadRecentVersions();
  }, [orgId, appGroupId, applicationId]);

  const loadRecentVersions = async () => {
    try {
      const response = await versionsApi.listVersions({
        orgId,
        appGroupId,
        applicationId,
        limit: RECENT_COUNT,
      });
      setRecentVersions(response.data || []);
    } catch (error) {
      console.error('Failed to load versions:', error);
      setRecentVersions([]);
    } finally {
      setInitialLoading(false);
    }
  };

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await loadRecentVersions();
      if (query) {
        await searchVersions(query);
      }
    } finally {
      setRefreshing(false);
    }
  };

  const searchVersions = async (searchQuery: string) => {
    setLoading(true);
    try {
      const response = await versionsApi.listVersions({
        orgId,
        appGroupId,
        applicationId,
        version: searchQuery,
        limit: 20,
      });
      setSearchResults(response.data || []);
    } catch (error) {
      console.error('Failed to search versions:', error);
      setSearchResults([]);
    } finally {
      setLoading(false);
    }
  };

  const handleQueryChange = (newQuery: string) => {
    setQuery(newQuery);

    if (debounceRef.current) {
      clearTimeout(debounceRef.current);
    }

    if (!newQuery) {
      setSearchResults(null);
      return;
    }

    debounceRef.current = setTimeout(() => {
      searchVersions(newQuery);
    }, 300);
  };

  useEffect(() => {
    return () => {
      if (debounceRef.current) {
        clearTimeout(debounceRef.current);
      }
    };
  }, []);

  const isSelected = (version: VersionListResponseModel) => value?.id === version.id;
  const isSelectedInRecent = value && recentVersions.some(v => v.id === value.id);

  if (initialLoading) {
    return (
      <div className="w-full rounded-lg border border-line bg-panel-2 px-3 py-2 text-ui text-muted">
        Loading versions...
      </div>
    );
  }

  return (
    <div className="space-y-3">
      {/* Recent versions as quick-select chips */}
      {recentVersions.length > 0 && (
        <div>
          <div className="flex items-center justify-between mb-2">
            <span className="text-ui-sm font-medium text-muted uppercase tracking-wide">Recent versions</span>
            <button
              type="button"
              onClick={handleRefresh}
              disabled={refreshing || disabled}
              className="inline-flex items-center gap-1 text-ui-sm text-muted hover:text-dim disabled:opacity-50 disabled:cursor-not-allowed"
              title="Refresh version list"
            >
              <svg className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
              </svg>
              Refresh
            </button>
          </div>
          <div className="flex flex-wrap gap-2">
            {recentVersions.map((version) => (
              <button
                key={version.id}
                type="button"
                disabled={disabled}
                onClick={() => onChange(isSelected(version) ? null : version)}
                className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border text-ui transition-colors disabled:opacity-50 disabled:cursor-not-allowed ${
                  isSelected(version)
                    ? 'border-accent bg-hover text-accent-text ring-1 ring-accent'
                    : 'border-line bg-panel text-dim hover:border-line hover:bg-panel-2'
                }`}
              >
                {isSelected(version) && (
                  <svg className="h-3.5 w-3.5 text-accent-text" viewBox="0 0 20 20" fill="currentColor">
                    <path fillRule="evenodd" d="M16.704 4.153a.75.75 0 01.143 1.052l-8 10.5a.75.75 0 01-1.127.075l-4.5-4.5a.75.75 0 011.06-1.06l3.894 3.893 7.48-9.817a.75.75 0 011.05-.143z" clipRule="evenodd" />
                  </svg>
                )}
                <span className="font-mono font-medium">{version.version}</span>
                {version.created_at && (
                  <span className={`text-ui-sm ${isSelected(version) ? 'text-accent-text' : 'text-faint'}`}>
                    {timeAgo(version.created_at)}
                  </span>
                )}
                {(tags?.get(version.id) ?? []).map((tag) => (
                  <Tag key={tag.label} color={tag.color}>
                    {tag.label}
                  </Tag>
                ))}
              </button>
            ))}
          </div>
        </div>
      )}

      {/* Selected version indicator (when not visible in recent chips) */}
      {value && !isSelectedInRecent && (
        <div className="flex items-center gap-2 px-3 py-2 rounded-lg border border-accent bg-hover">
          <svg className="h-4 w-4 text-accent-text flex-shrink-0" viewBox="0 0 20 20" fill="currentColor">
            <path fillRule="evenodd" d="M16.704 4.153a.75.75 0 01.143 1.052l-8 10.5a.75.75 0 01-1.127.075l-4.5-4.5a.75.75 0 011.06-1.06l3.894 3.893 7.48-9.817a.75.75 0 011.05-.143z" clipRule="evenodd" />
          </svg>
          <span className="text-ui text-accent-text">
            Selected: <span className="font-mono font-medium">{value.version}</span>
          </span>
          {value.created_at && (
            <span className="text-ui-sm text-accent-text">{formatDateTime(value.created_at, settings)}</span>
          )}
          {/* The same labels the chips carry. A version reached by search or by
              a prefilled link is still latest, live or a prerelease. */}
          {(tags?.get(value.id) ?? []).map((tag) => (
            <Tag key={tag.label} color={tag.color}>
              {tag.label}
            </Tag>
          ))}
          <button
            type="button"
            disabled={disabled}
            onClick={() => onChange(null)}
            className="ml-auto text-accent-text hover:text-accent-text disabled:opacity-50"
            title="Clear selection"
          >
            <svg className="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
      )}

      {/* Search input for finding older versions */}
      <div>
        <label className="block text-ui-sm font-medium text-muted uppercase tracking-wide mb-1">
          Search all versions
        </label>
        <div className="relative">
          <input
            type="text"
            value={query}
            onChange={(e) => handleQueryChange(e.target.value)}
            disabled={disabled}
            placeholder="Type to search older versions..."
            className="w-full rounded-lg border border-line bg-panel py-2 pl-3 pr-10 text-ui focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent disabled:bg-chip disabled:cursor-not-allowed"
          />
          <div className="absolute inset-y-0 right-0 flex items-center pr-3">
            {loading ? (
              <svg className="h-4 w-4 text-faint animate-spin" fill="none" viewBox="0 0 24 24">
                <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
                <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
              </svg>
            ) : (
              <svg className="h-4 w-4 text-faint" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
              </svg>
            )}
          </div>
        </div>

        {/* Search results */}
        {searchResults !== null && (
          <div className="mt-2 rounded-lg border border-line bg-panel shadow-sm overflow-hidden">
            {searchResults.length === 0 ? (
              <div className="px-4 py-3 text-ui text-muted">
                No versions found matching "{query}"
              </div>
            ) : (
              <ul className="divide-y divide-line-soft max-h-48 overflow-y-auto">
                {searchResults.map((version) => (
                  <li key={version.id}>
                    <button
                      type="button"
                      disabled={disabled}
                      onClick={() => {
                        onChange(isSelected(version) ? null : version);
                        setQuery('');
                        setSearchResults(null);
                      }}
                      className={`w-full text-left px-4 py-2 text-ui transition-colors ${
                        isSelected(version)
                          ? 'bg-hover text-accent-text'
                          : 'hover:bg-panel-2 text-dim'
                      }`}
                    >
                      <span className="flex items-center justify-between">
                        <span className="flex items-center gap-2">
                          {isSelected(version) && (
                            <svg className="h-4 w-4 text-accent-text flex-shrink-0" viewBox="0 0 20 20" fill="currentColor">
                              <path fillRule="evenodd" d="M16.704 4.153a.75.75 0 01.143 1.052l-8 10.5a.75.75 0 01-1.127.075l-4.5-4.5a.75.75 0 011.06-1.06l3.894 3.893 7.48-9.817a.75.75 0 011.05-.143z" clipRule="evenodd" />
                            </svg>
                          )}
                          <span className="font-mono font-medium">{version.version}</span>
                        </span>
                        {version.created_at && (
                          <span className="text-ui-sm text-faint">{formatDate(version.created_at, settings)}</span>
                        )}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
