import type { Config } from 'tailwindcss'

// Colors are driven by CSS variables (see src/index.css) so the same utility
// classes work in both dark and light themes. Each var is an "R G B" triplet,
// enabling Tailwind's <alpha-value> opacity modifiers.
const withVar = (v: string) => `rgb(var(${v}) / <alpha-value>)`

export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        bg: withVar('--c-bg'),
        panel: withVar('--c-panel'),
        'panel-2': withVar('--c-panel-2'),
        border: withVar('--c-border'),
        text: withVar('--c-text'),
        muted: withVar('--c-muted'),
        primary: withVar('--c-primary'),
        'primary-fg': withVar('--c-primary-fg'),
        success: withVar('--c-success'),
        warning: withVar('--c-warning'),
        danger: withVar('--c-danger'),
        info: withVar('--c-info'),
        accent: withVar('--c-accent'),
      },
      fontFamily: {
        sans: ['Inter', 'system-ui', 'PingFang SC', 'Microsoft YaHei', 'sans-serif'],
        mono: ['"JetBrains Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
      boxShadow: {
        panel: '0 1px 3px rgb(0 0 0 / 0.12), 0 1px 2px rgb(0 0 0 / 0.06)',
      },
    },
  },
  plugins: [],
} satisfies Config
