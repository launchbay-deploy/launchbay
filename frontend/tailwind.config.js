/** @type {import('tailwindcss').Config} */

// Colors resolve to the CSS variables declared in src/index.css, which is
// where the light and dark values live. See that file for the mapping onto
// the design file's token names.
const token = (name) => `var(--color-${name})`;

export default {
  content: [
    "./index.html",
    "./src/**/*.{js,ts,jsx,tsx}",
  ],
  // The theme is an explicit attribute rather than the OS media query, so a
  // user's saved preference can override the system setting.
  darkMode: ['class', '[data-theme="dark"]'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['"IBM Plex Sans"', 'system-ui', 'sans-serif'],
        mono: ['"IBM Plex Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
      // The design's type scale sits between Tailwind's steps. These are the
      // sizes it actually uses, named by role rather than by pixel value.
      fontSize: {
        'ui-2xs': ['9.5px', { lineHeight: '14px', letterSpacing: '0.06em' }],
        'ui-xs': ['10.5px', { lineHeight: '14px' }],
        'ui-sm': ['11.5px', { lineHeight: '16px' }],
        'ui': ['12.5px', { lineHeight: '18px' }],
        'ui-lg': ['14px', { lineHeight: '20px' }],
        'metric': ['19px', { lineHeight: '25px' }],
        'title': ['20px', { lineHeight: '26px' }],
      },
      colors: {
        canvas: token('canvas'),
        panel: token('panel'),
        'panel-2': token('panel-2'),
        head: token('head'),
        hover: token('hover'),
        chip: token('chip'),
        kbd: token('kbd'),
        avatar: token('avatar'),
        'row-alt': token('row-alt'),
        'row-hl': token('row-hl'),
        scrim: token('scrim'),
        line: token('line'),
        'line-soft': token('line-soft'),
        ink: token('ink'),
        dim: token('dim'),
        'dim-2': token('dim-2'),
        muted: token('muted'),
        faint: token('faint'),
        'faint-2': token('faint-2'),
        faintest: token('faintest'),
        'faintest-2': token('faintest-2'),
        accent: {
          DEFAULT: token('accent'),
          ink: token('accent-ink'),
          text: token('accent-text'),
          bg: token('accent-bg'),
          border: token('accent-border'),
        },
        ok: {
          DEFAULT: token('ok'),
          bg: token('ok-bg'),
          border: token('ok-border'),
          text: token('ok-text'),
        },
        err: {
          DEFAULT: token('err'),
          bg: token('err-bg'),
          border: token('err-border'),
          text: token('err-text'),
        },
        info: {
          DEFAULT: token('info'),
          bg: token('info-bg'),
          border: token('info-border'),
          text: token('info-text'),
        },
        purple: token('purple'),
        'check-ink': token('check-ink'),
        // Dimension value swatches. Referenced through the ValueChip
        // component rather than written by hand, so that every deploy target
        // tag in the app is drawn the same way.
        swatch: {
          blue: 'var(--swatch-blue)',
          purple: 'var(--swatch-purple)',
          amber: 'var(--swatch-amber)',
          teal: 'var(--swatch-teal)',
          green: 'var(--swatch-green)',
          pink: 'var(--swatch-pink)',
          red: 'var(--swatch-red)',
          gray: 'var(--swatch-gray)',
        },
      },
      borderRadius: {
        'chip': '3px',
        'ui': '5px',
        'ui-lg': '6px',
        'panel': '8px',
        'modal': '12px',
      },
      boxShadow: {
        'soft': '0 2px 10px rgba(0, 0, 0, 0.03)',
        'card': '0 0 0 1px rgba(0,0,0,0.03), 0 2px 8px rgba(0,0,0,0.04)',
        'menu': '0 8px 24px rgba(0, 0, 0, 0.18)',
        'modal': '0 24px 64px -8px rgba(0, 0, 0, 0.6)',
      },
    },
  },
  plugins: [],
}
