import type { SatelliteSettingResponseModel } from '../generated/src/models';

/**
 * The environment variable prefix a backend's name maps to: uppercased, with
 * hyphens as underscores.
 *
 * This mirrors `secretref.BackendEnvPrefix` on the server, and it is the only
 * part of the naming this side knows. Which variables exist, their order and
 * the `SATELLITE_`/`_VAULT_` scaffolding all arrive from the API, so a setting
 * added to a backend type shows up here without a frontend change.
 *
 * It exists at all because the create form has to show the names while the
 * backend's name is still being typed, and a round trip per keystroke is a
 * worse trade than one line of transformation. Everywhere the backend already
 * exists, the server sends names it resolved itself.
 */
export function backendEnvPrefix(name: string): string {
    return name.replace(/-/g, '_').toUpperCase();
}

/**
 * Fills a backend's prefix into the templates the backend-types endpoint
 * returns. Only the create form needs this.
 */
export function resolveSettingNames(
    settings: SatelliteSettingResponseModel[],
    backendName: string
): SatelliteSettingResponseModel[] {
    // With no name yet, the placeholder is left standing. Substituting an
    // empty prefix would print SATELLITE__VAULT_ADDR, and inventing a specimen
    // name would print a variable that is not the one to set.
    if (!backendName) return settings;

    const prefix = backendEnvPrefix(backendName);
    return settings.map((setting) => ({ ...setting, name: setting.name.replace('{prefix}', prefix) }));
}

interface SatelliteSettingsProps {
    /** Settings whose names are already final. */
    settings: SatelliteSettingResponseModel[];
    /**
     * What to say when there are none. There is always a reason, and the
     * reasons differ: Launchbay reads a centralized backend itself, while an
     * satellite reads a Kubernetes Secret from the cluster it already runs in.
     */
    emptyNote: string;
    /** Renders the names as not-yet-real, for a form with no name typed. */
    provisional?: boolean;
}

/**
 * What a satellite must be equipped with for one backend.
 *
 * Declaring a backend records that a store exists and does nothing to any
 * satellite. Without this, the only way to learn these names is to run a deploy
 * and read the failure, which names them one backend at a time.
 *
 * No settings is a real answer rather than an empty state, which is why the
 * caller has to supply the sentence that says why.
 */
export function SatelliteSettings({ settings, emptyNote, provisional = false }: SatelliteSettingsProps) {
    if (settings.length === 0) {
        return <p className="text-ui text-muted">{emptyNote}</p>;
    }

    return (
        <dl className="space-y-2">
            {settings.map((setting) => (
                <div key={setting.name} className="text-ui">
                    <dt className="flex flex-wrap items-baseline gap-2">
                        <code
                            className={`font-mono text-ui-sm px-1.5 py-0.5 rounded break-all bg-chip ${
                                provisional ? 'text-faint' : 'text-ink'
                            }`}
                        >
                            {setting.name}
                        </code>
                        <span className={`text-ui-sm ${setting.required ? 'text-accent-text' : 'text-faint'}`}>
                            {setting.required ? 'required' : 'optional'}
                        </span>
                    </dt>
                    <dd className="text-ui-sm text-muted mt-0.5">
                        {setting.description}
                        {/* An optional setting is only worth knowing about if
                            you also know what happens when you leave it out. */}
                        {!setting.required && setting.default_value && (
                            <>
                                {' '}
                                Defaults to <code className="font-mono">{setting.default_value}</code>.
                            </>
                        )}
                    </dd>
                </div>
            ))}
        </dl>
    );
}
