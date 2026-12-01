import { createContext, useContext, useState, useCallback, type ReactNode } from 'react';
import type { UserSettingsResponseModel } from '../generated/src/models';
import {
  UserSettingsResponseModelDateFormatEnum,
  UserSettingsResponseModelClockFormatEnum,
  UserSettingsResponseModelTimezoneEnum,
  UserSettingsResponseModelThemeEnum,
} from '../generated/src/models';
import { authenticationApi } from '../api/config';

interface UserSettingsContextType {
  settings: UserSettingsResponseModel;
  updateSettings: (settings: Partial<UserSettingsResponseModel>) => Promise<void>;
  setDefaultLocation: (location: string | null) => Promise<void>;
}

const defaultSettings: UserSettingsResponseModel = {
  date_format: UserSettingsResponseModelDateFormatEnum.Browser,
  clock_format: UserSettingsResponseModelClockFormatEnum.Browser,
  timezone: UserSettingsResponseModelTimezoneEnum.Browser,
  timezone_offset_hours: 0,
  theme: UserSettingsResponseModelThemeEnum.System,
  default_location: null,
};

const UserSettingsContext = createContext<UserSettingsContextType>({
  settings: defaultSettings,
  updateSettings: async () => {},
  setDefaultLocation: async () => {},
});

export function UserSettingsProvider({ initialSettings, children }: { initialSettings?: UserSettingsResponseModel; children: ReactNode }) {
  const [settings, setSettings] = useState<UserSettingsResponseModel>(initialSettings ?? defaultSettings);

  const updateSettings = useCallback(async (patch: Partial<UserSettingsResponseModel>) => {
    const result = await authenticationApi.updateMySettings({
      updateUserSettingsRequestModel: {
        date_format: patch.date_format ?? settings.date_format,
        clock_format: patch.clock_format ?? settings.clock_format,
        timezone: patch.timezone ?? settings.timezone,
        timezone_offset_hours: patch.timezone_offset_hours ?? settings.timezone_offset_hours,
        theme: patch.theme ?? settings.theme,
        ...(patch.default_location !== undefined ? { default_location: patch.default_location ?? '' } : {}),
      },
    });
    setSettings(result);
  }, [settings]);

  const setDefaultLocation = useCallback(async (location: string | null) => {
    const result = await authenticationApi.updateMySettings({
      updateUserSettingsRequestModel: {
        default_location: location ?? '',
      },
    });
    setSettings(result);
  }, []);

  return (
    <UserSettingsContext.Provider value={{ settings, updateSettings, setDefaultLocation }}>
      {children}
    </UserSettingsContext.Provider>
  );
}

export function useUserSettings() {
  return useContext(UserSettingsContext);
}

/**
 * Parse a default_location string into its type and ID.
 * Format: "app-group:<id>" or "app:<id>"
 */
export function parseDefaultLocation(location: string | null): { type: 'app-group' | 'app'; id: string } | null {
  if (!location) return null;
  const match = location.match(/^(app-group|app):(.+)$/);
  if (!match) return null;
  return { type: match[1] as 'app-group' | 'app', id: match[2] };
}
