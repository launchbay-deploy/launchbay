import { Link } from 'react-router-dom';
import type { LucideIcon } from 'lucide-react';

interface NavItemProps {
  to: string;
  icon: LucideIcon;
  label: string;
  active: boolean;
  /** Small mono figure on the right, such as a count. */
  aside?: string;
}

/** One row of the sidebar's primary or secondary navigation. */
export function NavItem({ to, icon: Icon, label, active, aside }: NavItemProps) {
  return (
    <Link
      to={to}
      className={`flex h-7 items-center gap-2 rounded-ui px-2 text-ui transition-colors ${
        active ? 'bg-hover text-ink' : 'text-dim hover:bg-hover hover:text-ink'
      }`}
      aria-current={active ? 'page' : undefined}
    >
      <Icon size={14} strokeWidth={1.75} className={active ? 'text-ink' : 'text-faint'} />
      <span className="flex-1 truncate">{label}</span>
      {aside !== undefined && <span className="font-mono text-ui-xs text-faint">{aside}</span>}
    </Link>
  );
}
