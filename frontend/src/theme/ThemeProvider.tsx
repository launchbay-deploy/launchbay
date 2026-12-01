import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useUserSettings } from '../contexts/UserSettingsContext';
import { UserSettingsResponseModelThemeEnum as Theme } from '../generated/src/models';

export type ThemeChoice = 'system' | 'light' | 'dark';
export type ResolvedTheme = 'light' | 'dark';

/** localStorage key read by the inline script in index.html before first paint. */
export const THEME_STORAGE_KEY = 'launchbay.theme';

interface ThemeContextValue {
  /** What the user chose in Preferences. */
  choice: ThemeChoice;
  /** What is on screen: the choice, or the OS setting when the choice is system. */
  resolved: ResolvedTheme;
}

const ThemeContext = createContext<ThemeContextValue>({ choice: 'system', resolved: 'light' });

const query = () => window.matchMedia('(prefers-color-scheme: dark)');

function resolve(choice: ThemeChoice): ResolvedTheme {
  if (choice === 'system') return query().matches ? 'dark' : 'light';
  return choice;
}

function apply(resolved: ResolvedTheme) {
  document.documentElement.setAttribute('data-theme', resolved);
}

/**
 * Keeps the document's theme attribute in step with the user's saved choice.
 *
 * The choice is persisted server-side with the other preferences, so it
 * follows the user between browsers. It is mirrored into localStorage purely
 * so the inline script in index.html can apply it before React has loaded;
 * nothing reads that copy afterwards. When the choice is "system" the OS
 * setting is watched, so switching the OS appearance re-themes the page
 * without a reload.
 */
export function ThemeProvider({ children }: { children: ReactNode }) {
  const { settings } = useUserSettings();
  const choice: ThemeChoice = (settings.theme as ThemeChoice) ?? Theme.System;
  const [resolved, setResolved] = useState<ResolvedTheme>(() => resolve(choice));

  useEffect(() => {
    try {
      localStorage.setItem(THEME_STORAGE_KEY, choice);
    } catch {
      // Private mode or blocked storage: the flash-avoidance is lost, nothing else.
    }
    const next = resolve(choice);
    setResolved(next);
    apply(next);

    if (choice !== 'system') return;
    const mq = query();
    const onChange = () => {
      const current = resolve('system');
      setResolved(current);
      apply(current);
    };
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, [choice]);

  const value = useMemo(() => ({ choice, resolved }), [choice, resolved]);
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme() {
  return useContext(ThemeContext);
}
