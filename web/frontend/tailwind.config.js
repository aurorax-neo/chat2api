/** @type {import('tailwindcss').Config} */
const semantic = (varName) =>
  `color-mix(in oklab, var(${varName}) calc(<alpha-value> * 100%), transparent)`

export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        background: semantic('--color-background'),
        foreground: semantic('--color-foreground'),
        card: {
          DEFAULT: semantic('--color-card'),
          foreground: semantic('--color-card-foreground'),
        },
        popover: {
          DEFAULT: semantic('--color-popover'),
          foreground: semantic('--color-popover-foreground'),
        },
        primary: {
          DEFAULT: semantic('--color-primary'),
          foreground: semantic('--color-primary-foreground'),
        },
        secondary: {
          DEFAULT: semantic('--color-secondary'),
          foreground: semantic('--color-secondary-foreground'),
        },
        muted: {
          DEFAULT: semantic('--color-muted'),
          foreground: semantic('--color-muted-foreground'),
        },
        accent: {
          DEFAULT: semantic('--color-accent'),
          foreground: semantic('--color-accent-foreground'),
        },
        destructive: {
          DEFAULT: semantic('--color-destructive'),
          foreground: semantic('--color-destructive-foreground'),
        },
        border: semantic('--color-border'),
        input: semantic('--color-input'),
        ring: semantic('--color-ring'),
        sidebar: semantic('--color-sidebar'),
        success: semantic('--color-success'),
        warning: semantic('--color-warning'),
        info: semantic('--color-info'),
      },
      fontFamily: {
        sans: [
          'Inter',
          'Noto Sans SC',
          'PingFang SC',
          'Hiragino Sans GB',
          'Microsoft YaHei',
          '-apple-system',
          'BlinkMacSystemFont',
          'Segoe UI',
          'sans-serif',
        ],
        mono: [
          'JetBrains Mono',
          'Cascadia Mono',
          'Fira Code',
          'ui-monospace',
          'SFMono-Regular',
          'Menlo',
          'monospace',
        ],
      },
      borderRadius: {
        card: 'var(--radius-card)',
        control: 'var(--radius-control)',
      },
      boxShadow: {
        card: 'var(--bui-shadow-card)',
        raised: 'var(--bui-shadow-raised)',
        overlay: 'var(--bui-shadow-overlay)',
      },
    },
  },
  plugins: [],
}
