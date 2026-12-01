import { useState } from 'react';
import { Monitor, Moon, Sun, type LucideIcon } from 'lucide-react';
import { useUserSettings, parseDefaultLocation } from '../contexts/UserSettingsContext';
import {
  UserSettingsResponseModelDateFormatEnum as DateFormat,
  UserSettingsResponseModelClockFormatEnum as ClockFormat,
  UserSettingsResponseModelTimezoneEnum as Timezone,
  UserSettingsResponseModelThemeEnum as Theme,
} from '../generated/src/models';
import { formatDateTime } from '../utils/datetime';
import { ConnectedAppsSettings } from '../components/ConnectedAppsSettings';

const THEME_OPTIONS: { value: Theme; label: string; hint: string; icon: LucideIcon }[] = [
  { value: Theme.System, label: 'System', hint: 'Follows your operating system', icon: Monitor },
  { value: Theme.Light, label: 'Light', hint: 'Always light', icon: Sun },
  { value: Theme.Dark, label: 'Dark', hint: 'Always dark', icon: Moon },
];

const DATE_FORMAT_OPTIONS = [
  { value: DateFormat.Browser, label: 'Browser default' },
  { value: DateFormat.Iso8601, label: 'ISO 8601 (2026-02-17)' },
  { value: DateFormat.Us, label: 'US (2/17/2026)' },
  { value: DateFormat.Eu, label: 'EU (17/02/2026)' },
  { value: DateFormat.Dot, label: 'Dot (17.02.2026)' },
  { value: DateFormat.Friendly, label: 'Friendly (5m ago)' },
];

const CLOCK_FORMAT_OPTIONS = [
  { value: ClockFormat.Browser, label: 'Browser default' },
  { value: ClockFormat._24h, label: '24-hour (14:30)' },
  { value: ClockFormat._12h, label: '12-hour (2:30 PM)' },
];

const TIMEZONE_OPTIONS = [
  { value: Timezone.Browser, label: 'Browser default' },
  { value: Timezone.Utc, label: 'UTC' },
  { value: Timezone.Offset, label: 'Custom offset' },
];

const OFFSET_OPTIONS = Array.from({ length: 27 }, (_, i) => i - 12); // -12 to +14

export default function UserSettings() {
  const { settings, updateSettings, setDefaultLocation } = useUserSettings();
  const [clearingDefault, setClearingDefault] = useState(false);
  const [dateFormat, setDateFormat] = useState(settings.date_format);
  const [clockFormat, setClockFormat] = useState(settings.clock_format);
  const [timezone, setTimezone] = useState(settings.timezone);
  const [timezoneOffset, setTimezoneOffset] = useState(settings.timezone_offset_hours);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [themeError, setThemeError] = useState<string | null>(null);

  // Applied on click rather than behind the Save button: the change is visible
  // immediately, and a preference you can see needs no confirmation step.
  const chooseTheme = async (theme: Theme) => {
    if (theme === settings.theme) return;
    setThemeError(null);
    try {
      await updateSettings({ theme });
    } catch (error: any) {
      setThemeError('Could not save the theme: ' + error.message);
    }
  };

  const handleSave = async () => {
    setSaving(true);
    setSaved(false);
    try {
      await updateSettings({
        date_format: dateFormat,
        clock_format: clockFormat,
        timezone: timezone,
        timezone_offset_hours: timezoneOffset,
      });
      setSaved(true);
      setTimeout(() => setSaved(false), 2000);
    } catch (error: any) {
      alert('Failed to save settings: ' + error.message);
    } finally {
      setSaving(false);
    }
  };

  const hasChanges =
    dateFormat !== settings.date_format ||
    clockFormat !== settings.clock_format ||
    timezone !== settings.timezone ||
    timezoneOffset !== settings.timezone_offset_hours;

  const previewSettings = {
    date_format: dateFormat,
    clock_format: clockFormat,
    timezone: timezone,
    timezone_offset_hours: timezoneOffset,
  };

  return (
    <div>
      <h1 className="text-title font-semibold text-ink mb-6">Preferences</h1>

      <div className="space-y-6">
        {/* Appearance */}
        <div className="bg-panel border border-line rounded-panel">
          <div className="px-6 py-4 border-b border-line">
            <h2 className="text-ui-lg font-semibold text-ink">Appearance</h2>
          </div>
          <div className="px-6 py-4">
            <div className="grid grid-cols-3 gap-2" role="radiogroup" aria-label="Theme">
              {THEME_OPTIONS.map(({ value, label, hint, icon: Icon }) => {
                const selected = settings.theme === value;
                return (
                  <button
                    key={value}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    onClick={() => void chooseTheme(value)}
                    className={`flex items-center gap-3 rounded-md border px-3 py-2.5 text-left transition-colors ${
                      selected
                        ? 'border-accent bg-hover text-ink'
                        : 'border-line text-dim hover:border-faintest hover:bg-hover'
                    }`}
                  >
                    <Icon size={16} strokeWidth={1.75} className={selected ? 'text-accent' : 'text-faint'} />
                    <span className="flex flex-col">
                      <span className="text-ui font-medium">{label}</span>
                      <span className="text-ui-xs text-faint">{hint}</span>
                    </span>
                  </button>
                );
              })}
            </div>
            {themeError && (
              <p role="alert" className="mt-3 text-ui-sm text-err-text">{themeError}</p>
            )}
          </div>
        </div>

        {/* Date & Time */}
        <div className="bg-panel border border-line rounded-panel">
          <div className="px-6 py-4 border-b border-line">
            <h2 className="text-ui-lg font-semibold text-ink">Date & Time</h2>
          </div>
          <div className="px-6 py-4 space-y-5">
            {/* Date Format */}
            <div>
              <label className="block text-ui font-medium text-dim mb-2">Date format</label>
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
                {DATE_FORMAT_OPTIONS.map((option) => (
                  <RadioChip
                    key={option.value}
                    name="date_format"
                    selected={dateFormat === option.value}
                    onSelect={() => setDateFormat(option.value)}
                    label={option.label}
                  />
                ))}
              </div>
            </div>

            {/* Clock Format */}
            <div>
              <label className="block text-ui font-medium text-dim mb-2">Clock format</label>
              <div className="flex flex-wrap gap-2">
                {CLOCK_FORMAT_OPTIONS.map((option) => (
                  <RadioChip
                    key={option.value}
                    name="clock_format"
                    selected={clockFormat === option.value}
                    onSelect={() => setClockFormat(option.value)}
                    label={option.label}
                  />
                ))}
              </div>
            </div>

            {/* Timezone */}
            <div>
              <label className="block text-ui font-medium text-dim mb-2">Timezone</label>
              <div className="flex flex-wrap gap-2">
                {TIMEZONE_OPTIONS.map((option) => (
                  <RadioChip
                    key={option.value}
                    name="timezone"
                    selected={timezone === option.value}
                    onSelect={() => setTimezone(option.value)}
                    label={option.label}
                  />
                ))}
              </div>
              {timezone === Timezone.Offset && (
                <div className="mt-2">
                  <select
                    value={timezoneOffset}
                    onChange={(e) => setTimezoneOffset(Number(e.target.value))}
                    className="block w-40 rounded-ui-lg border border-line bg-panel-2 px-2 py-1.5 text-ui text-ink focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent"
                  >
                    {OFFSET_OPTIONS.map((offset) => (
                      <option key={offset} value={offset}>
                        UTC{offset >= 0 ? `+${offset}` : offset}
                      </option>
                    ))}
                  </select>
                </div>
              )}
            </div>

            {/* Preview */}
            <div className="pt-3 border-t border-line-soft">
              <div className="flex items-center justify-between">
                <div>
                  <span className="text-ui text-muted mr-3">Preview:</span>
                  <span className="text-ui font-mono text-dim">
                    {formatDateTime(new Date(), previewSettings)}
                  </span>
                </div>
                <div className="flex items-center gap-3">
                  {saved && (
                    <span className="text-ui text-ok-text">Saved</span>
                  )}
                  <button
                    onClick={handleSave}
                    disabled={!hasChanges || saving}
                    className={`h-[30px] px-3 text-ui font-semibold rounded-ui-lg transition-colors ${
                      hasChanges && !saving
                        ? 'bg-accent text-accent-ink hover:brightness-105'
                        : 'bg-panel-2 text-faint border border-line cursor-not-allowed'
                    }`}
                  >
                    {saving ? 'Saving...' : 'Save'}
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        {/* Default Location */}
        <div className="bg-panel border border-line rounded-panel">
          <div className="px-6 py-4 border-b border-line">
            <h2 className="text-ui-lg font-semibold text-ink">Default Location</h2>
            <p className="text-ui text-muted mt-1">Where to navigate when you open the app. Set this from an app group or application page.</p>
          </div>
          <div className="px-6 py-4">
            {settings.default_location ? (() => {
              const parsed = parseDefaultLocation(settings.default_location);
              return (
                <div className="flex items-center justify-between">
                  <div>
                    <span className="text-ui text-dim">
                      {parsed?.type === 'app-group' ? 'App Group' : 'Application'}:
                    </span>
                    <span className="ml-2 text-ui font-mono text-muted">{parsed?.id}</span>
                  </div>
                  <button
                    onClick={async () => {
                      setClearingDefault(true);
                      try {
                        await setDefaultLocation(null);
                      } catch (error: any) {
                        alert('Failed to clear default: ' + error.message);
                      } finally {
                        setClearingDefault(false);
                      }
                    }}
                    disabled={clearingDefault}
                    className="h-[30px] px-3 text-ui font-medium text-err-text bg-err-bg border border-err-border rounded-ui-lg hover:brightness-95 disabled:opacity-50"
                  >
                    {clearingDefault ? 'Clearing...' : 'Clear'}
                  </button>
                </div>
              );
            })() : (
              <p className="text-ui text-faint">No default location set.</p>
            )}
          </div>
        </div>

        <ConnectedAppsSettings />
      </div>
    </div>
  );
}

function RadioChip({ name, selected, onSelect, label }: {
  name: string;
  selected: boolean;
  onSelect: () => void;
  label: string;
}) {
  return (
    <label
      className={`flex items-center px-3 py-2 rounded-ui-lg border cursor-pointer transition-colors text-ui ${
        selected
          ? 'border-accent bg-hover text-ink font-medium'
          : 'border-line text-dim hover:border-faintest hover:bg-hover'
      }`}
    >
      <input
        type="radio"
        name={name}
        checked={selected}
        onChange={onSelect}
        className="sr-only"
      />
      {label}
    </label>
  );
}
