import { useState } from 'react';

interface DefaultStarButtonProps {
  isDefault: boolean;
  onClick: () => Promise<void>;
  size?: 'sm' | 'md';
}

export default function DefaultStarButton({ isDefault, onClick, size = 'sm' }: DefaultStarButtonProps) {
  const [loading, setLoading] = useState(false);

  const handleClick = async () => {
    setLoading(true);
    try {
      await onClick();
    } finally {
      setLoading(false);
    }
  };

  const iconSize = size === 'sm' ? 'w-4 h-4' : 'w-5 h-5';
  const padding = size === 'sm' ? 'p-1.5' : 'p-2';

  return (
    <div className="relative group">
      <button
        onClick={handleClick}
        disabled={loading}
        className={`${padding} rounded-md transition-all duration-150 disabled:opacity-50 ${
          isDefault
            ? 'text-accent'
            : 'text-faintest hover:text-accent'
        }`}
        aria-label={isDefault ? 'Default location' : 'Set as default location'}
      >
        {isDefault ? (
          <svg className={iconSize} viewBox="0 0 24 24" fill="currentColor" stroke="currentColor" strokeWidth={0.5}>
            <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
          </svg>
        ) : (
          <svg className={iconSize} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
            <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
          </svg>
        )}
      </button>
      <div className="absolute z-10 invisible group-hover:visible bg-ink text-canvas text-ui-sm rounded py-1 px-2 bottom-full left-1/2 -translate-x-1/2 mb-1 whitespace-nowrap pointer-events-none">
        {isDefault ? 'Default location' : 'Set as default'}
        <div className="absolute top-full left-1/2 -translate-x-1/2 border-4 border-transparent border-t-ink" />
      </div>
    </div>
  );
}
