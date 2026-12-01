import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { ChevronDown, ChevronRight, Plus } from 'lucide-react';
import { useApplicationGroups } from '../../contexts/ApplicationGroupsContext';
import type { ApplicationSignal } from './applicationSignal';

interface AppGroupTreeProps {
  orgSlug: string;
  /** The group named in the URL, if any. Expanded by default. */
  currentGroupId?: string;
  /** The application named in the URL, if any. Highlighted. */
  currentApplicationId?: string;
  signals: Record<string, ApplicationSignal>;
}

/**
 * The sidebar's tree of application groups and their applications.
 *
 * A group's chevron toggles it; its name navigates to its applications page
 * and opens it. Applications load the first time a group opens and stay
 * cached in the application-groups context, so reopening costs nothing.
 */
export function AppGroupTree({ orgSlug, currentGroupId, currentApplicationId, signals }: AppGroupTreeProps) {
  const { groups, applicationsByGroup, loadApplications } = useApplicationGroups();
  const [open, setOpen] = useState<Record<string, boolean>>({});

  // The group you are in should be visible without a click, and stays open
  // after you leave it so the tree does not jump around as you navigate.
  useEffect(() => {
    if (currentGroupId) setOpen((prev) => (prev[currentGroupId] ? prev : { ...prev, [currentGroupId]: true }));
  }, [currentGroupId]);

  useEffect(() => {
    for (const id of Object.keys(open)) {
      if (open[id]) void loadApplications(id);
    }
  }, [open, loadApplications]);

  const toggle = (id: string) => setOpen((prev) => ({ ...prev, [id]: !prev[id] }));
  const base = `/orgs/${orgSlug}/application-groups`;

  return (
    <div className="flex flex-col gap-px px-2 pt-2">
      <div className="flex h-[26px] items-center px-2">
        <span className="font-mono text-ui-2xs uppercase text-faint">App groups</span>
        <span className="flex-1" />
        <Link
          to={`${base}/new`}
          className="rounded-ui p-0.5 text-faint hover:bg-hover hover:text-ink"
          aria-label="New application group"
          title="New application group"
        >
          <Plus size={12} strokeWidth={2} />
        </Link>
      </div>

      {groups.map((group) => {
        const isOpen = Boolean(open[group.id]);
        const apps = applicationsByGroup[group.id];
        const Chevron = isOpen ? ChevronDown : ChevronRight;
        const groupActive = group.id === currentGroupId && !currentApplicationId;
        return (
          <div key={group.id}>
            <div
              className={`flex h-[26px] items-center gap-1.5 rounded-ui pr-2 ${
                groupActive ? 'bg-hover' : 'hover:bg-hover'
              }`}
            >
              <button
                type="button"
                onClick={() => toggle(group.id)}
                className="flex h-full w-6 shrink-0 items-center justify-center text-faint hover:text-ink"
                aria-label={isOpen ? `Collapse ${group.name}` : `Expand ${group.name}`}
                aria-expanded={isOpen}
              >
                <Chevron size={12} strokeWidth={2} />
              </button>
              <Link
                to={`${base}/${group.id}/applications`}
                onClick={() => setOpen((prev) => ({ ...prev, [group.id]: true }))}
                className={`flex-1 truncate text-ui font-medium ${groupActive ? 'text-ink' : 'text-dim hover:text-ink'}`}
              >
                {group.name}
              </Link>
              {apps && <span className="font-mono text-ui-xs text-faint-2">{apps.length}</span>}
            </div>

            {isOpen && apps && apps.map((app) => {
              const active = app.id === currentApplicationId;
              const signal = signals[app.id];
              return (
                <Link
                  key={app.id}
                  to={`${base}/${group.id}/applications/${app.id}`}
                  className={`relative flex h-[26px] items-center gap-[7px] rounded-ui pl-[26px] pr-2 text-ui ${
                    active ? 'bg-hover font-medium text-ink' : 'text-dim hover:bg-hover hover:text-ink'
                  }`}
                  aria-current={active ? 'page' : undefined}
                >
                  {active && <span className="absolute left-0 top-1.5 h-3.5 w-0.5 rounded-sm bg-accent" />}
                  {/* The dot is the deploy signal and keeps its color when the
                      application is selected; the bar and row say which one is open. */}
                  <span
                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                      signal === 'failed' ? 'bg-err' : signal === 'ok' ? 'bg-ok' : 'bg-faintest'
                    }`}
                    aria-hidden
                  />
                  <span className="truncate">{app.name}</span>
                </Link>
              );
            })}
            {isOpen && apps && apps.length === 0 && (
              <div className="flex h-[26px] items-center pl-[26px] text-ui-sm text-faint">No applications</div>
            )}
          </div>
        );
      })}
    </div>
  );
}
