import { Menu, MenuButton, MenuItem, MenuItems } from '@headlessui/react';
import { ChevronsUpDown, Info, LogOut, SlidersHorizontal, type LucideIcon } from 'lucide-react';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../../auth/AuthContext';
import { AboutDialog } from './AboutDialog';

interface UserMenuProps {
  organizationName?: string;
}

/** The block at the foot of the sidebar: who is signed in, and the way out. */
export function UserMenu({ organizationName }: UserMenuProps) {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  // Outside the menu, which closes as soon as an item is chosen.
  const [aboutOpen, setAboutOpen] = useState(false);
  const name = user?.name || user?.email || 'Signed in';
  const initial = name.charAt(0).toUpperCase();

  return (
    <>
      <Menu as="div" className="relative">
        <MenuButton className="flex h-12 w-full items-center gap-[9px] px-3 text-left hover:bg-hover">
          {user?.picture ? (
            <img src={user.picture} alt="" className="h-6 w-6 shrink-0 rounded-full" />
          ) : (
            <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-avatar text-[11px] font-semibold text-dim">
              {initial}
            </span>
          )}
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate text-[12px] font-medium leading-4 text-ink">{name}</span>
            {organizationName && (
              <span className="truncate text-ui-xs leading-[14px] text-faint">{organizationName}</span>
            )}
          </span>
          <ChevronsUpDown size={13} className="shrink-0 text-faint" />
        </MenuButton>
        <MenuItems
          anchor="top start"
          className="z-50 mt-[-4px] w-[224px] rounded-ui-lg border border-line bg-panel p-1 shadow-menu focus:outline-none [--anchor-gap:4px]"
        >
          <UserMenuItem icon={SlidersHorizontal} label="Preferences" onClick={() => navigate('/settings')} />
          <UserMenuItem icon={Info} label="About Launchbay" onClick={() => setAboutOpen(true)} />
          <UserMenuItem icon={LogOut} label="Sign out" onClick={logout} />
        </MenuItems>
      </Menu>
      <AboutDialog open={aboutOpen} onClose={() => setAboutOpen(false)} />
    </>
  );
}

function UserMenuItem({ icon: Icon, label, onClick }: { icon: LucideIcon; label: string; onClick: () => void }) {
  return (
    <MenuItem>
      <button
        type="button"
        onClick={onClick}
        className="flex w-full items-center gap-2 rounded-ui px-2 py-1.5 text-ui text-dim data-[focus]:bg-hover data-[focus]:text-ink"
      >
        <Icon size={13} className="text-faint" />
        {label}
      </button>
    </MenuItem>
  );
}
