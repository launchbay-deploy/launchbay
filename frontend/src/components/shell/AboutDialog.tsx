import type { ReactNode } from 'react';
import { backendUrl, frontendVersion } from '../../api/config';
import { useInstallation } from '../../hooks/useInstallation';
import { useMyOrganization } from '../../org/MyOrganizationContext';
import { CopyButton } from '../UI/CopyButton';
import { Modal } from '../UI/Modal';

interface AboutDialogProps {
  open: boolean;
  onClose: () => void;
}

/**
 * What someone reporting a problem or scripting against the API needs to know
 * about where they are: which versions are running, which organization they
 * are in, and where the API and MCP server live. The organization's ID never
 * appears in the UI's own URLs, which use its slug, so this is where to find it.
 */
export function AboutDialog({ open, onClose }: AboutDialogProps) {
  const organization = useMyOrganization();
  // Asked each time it opens, so it never shows a version from before an upgrade.
  const state = useInstallation(open);

  const installation = state.kind === 'loaded' ? state.installation : undefined;
  const unavailableText = state.kind === 'loading' ? 'Loading…' : 'Could not be loaded';
  const backendVersion = installation?.version ?? unavailableText;

  return (
    <Modal open={open} onClose={onClose} title="About Launchbay" width="max-w-[560px]">
      {/* The modal leaves its body unpadded; the header's px-5 is matched here. */}
      <dl className="divide-y divide-line px-5 py-1">
        <Row
          label="Versions"
          copy={installation && `backend ${installation.version} / frontend ${frontendVersion}`}
        >
          <span className="text-ui text-ink">
            Backend <Mono>{backendVersion}</Mono>
            <span className="px-2 text-faint">·</span>
            Frontend <Mono>{frontendVersion}</Mono>
          </span>
        </Row>

        {organization && (
          <Row
            label="Organization"
            hint={
              <>
                Use the ID as <code className="font-mono text-ink">org_id</code> in API paths.
              </>
            }
            copy={organization.orgId}
          >
            <span className="flex flex-col gap-0.5">
              <span className="text-ui text-ink">{organization.displayName}</span>
              <Mono>{organization.orgId}</Mono>
            </span>
          </Row>
        )}

        <Row label="API URL" copy={backendUrl}>
          <Mono>{backendUrl}</Mono>
        </Row>

        <Row label="MCP server" copy={installation?.mcp_url ?? undefined}>
          {installation ? (
            installation.mcp_url ? (
              <Mono>{installation.mcp_url}</Mono>
            ) : (
              <span className="text-ui text-dim">
                Not enabled on this installation. The installation's operator can enable it.
              </span>
            )
          ) : (
            <span className="text-ui text-faint">{unavailableText}</span>
          )}
        </Row>
      </dl>
    </Modal>
  );
}

function Row({
  label,
  hint,
  copy,
  children,
}: {
  label: string;
  hint?: ReactNode;
  /** When set, a button copies this value. */
  copy?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5 py-4">
      <dt className="text-ui-xs font-medium uppercase tracking-wide text-faint">{label}</dt>
      <dd className="flex items-start gap-2">
        <span className="min-w-0 flex-1 break-all">{children}</span>
        {copy && <CopyButton value={copy} className="shrink-0 whitespace-nowrap" />}
      </dd>
      {hint && <dd className="text-ui-xs leading-relaxed text-dim">{hint}</dd>}
    </div>
  );
}

function Mono({ children }: { children: ReactNode }) {
  return <code className="font-mono text-ui text-ink">{children}</code>;
}
