import sourcesBrand from '../extensions/sources-brand/tokens.mjs'
/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}', '../extensions/sources-ui/**/*.{vue,ts}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        // Shared CSS-variable palettes; no private backend theme settings.
        primary: sourcesBrand.primary,
        // 辅助色 - 深蓝灰
        accent: {
          50: '#f8fafc',
          100: '#f1f5f9',
          200: '#e2e8f0',
          300: '#cbd5e1',
          400: '#94a3b8',
          500: '#64748b',
          600: '#475569',
          700: '#334155',
          800: '#1e293b',
          900: '#0f172a',
          950: '#020617'
        },
        // 深色模式背景
        dark: {
          50: 'rgb(var(--console-neutral-50, 248 250 252) / <alpha-value>)',
          100: 'rgb(var(--console-neutral-100, 241 245 249) / <alpha-value>)',
          200: 'rgb(var(--console-neutral-200, 226 232 240) / <alpha-value>)',
          300: 'rgb(var(--console-neutral-300, 203 213 225) / <alpha-value>)',
          400: 'rgb(var(--console-neutral-400, 148 163 184) / <alpha-value>)',
          500: 'rgb(var(--console-neutral-500, 100 116 139) / <alpha-value>)',
          600: 'rgb(var(--console-neutral-600, 71 85 105) / <alpha-value>)',
          700: 'rgb(var(--console-neutral-700, 51 65 85) / <alpha-value>)',
          800: 'rgb(var(--console-neutral-800, 30 41 59) / <alpha-value>)',
          900: 'rgb(var(--console-neutral-900, 15 23 42) / <alpha-value>)',
          950: 'rgb(var(--console-neutral-950, 2 6 23) / <alpha-value>)'
        }
      },
      fontFamily: {
        sans: [
          'system-ui',
          '-apple-system',
          'BlinkMacSystemFont',
          'Segoe UI',
          'Roboto',
          'Helvetica Neue',
          'Arial',
          'PingFang SC',
          'Hiragino Sans GB',
          'Microsoft YaHei',
          'sans-serif'
        ],
        mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'Monaco', 'Consolas', 'monospace']
      },
      boxShadow: {
        glass: '0 8px 32px rgba(0, 0, 0, 0.08)',
        'glass-sm': '0 4px 16px rgba(0, 0, 0, 0.06)',
        glow: sourcesBrand.effects.glow,
        'glow-lg': sourcesBrand.effects.glowLarge,
        card: '0 1px 3px rgba(0, 0, 0, 0.04), 0 1px 2px rgba(0, 0, 0, 0.06)',
        'card-hover': '0 10px 40px rgba(0, 0, 0, 0.08)',
        'inner-glow': 'inset 0 1px 0 rgba(255, 255, 255, 0.1)'
      },
      backgroundImage: {
        'gradient-radial': 'radial-gradient(var(--tw-gradient-stops))',
        'gradient-primary': sourcesBrand.effects.gradient,
        'gradient-dark': 'linear-gradient(135deg, #1e293b 0%, #0f172a 100%)',
        'gradient-glass':
          'linear-gradient(135deg, rgba(255,255,255,0.1) 0%, rgba(255,255,255,0.05) 100%)',
        'mesh-gradient':
          sourcesBrand.effects.mesh
      },
      animation: {
        'fade-in': 'fadeIn 0.3s ease-out',
        'slide-up': 'slideUp 0.3s ease-out',
        'slide-down': 'slideDown 0.3s ease-out',
        'slide-in-right': 'slideInRight 0.3s ease-out',
        'scale-in': 'scaleIn 0.2s ease-out',
        'pulse-slow': 'pulse 3s cubic-bezier(0.4, 0, 0.6, 1) infinite',
        shimmer: 'shimmer 2s linear infinite',
        glow: 'glow 2s ease-in-out infinite alternate'
      },
      keyframes: {
        fadeIn: {
          '0%': { opacity: '0' },
          '100%': { opacity: '1' }
        },
        slideUp: {
          '0%': { opacity: '0', transform: 'translateY(10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideDown: {
          '0%': { opacity: '0', transform: 'translateY(-10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideInRight: {
          '0%': { opacity: '0', transform: 'translateX(20px)' },
          '100%': { opacity: '1', transform: 'translateX(0)' }
        },
        scaleIn: {
          '0%': { opacity: '0', transform: 'scale(0.95)' },
          '100%': { opacity: '1', transform: 'scale(1)' }
        },
        shimmer: {
          '0%': { backgroundPosition: '-200% 0' },
          '100%': { backgroundPosition: '200% 0' }
        },
        glow: {
          '0%': { boxShadow: sourcesBrand.effects.glow },
          '100%': { boxShadow: sourcesBrand.effects.glowEnd }
        }
      },
      backdropBlur: {
        xs: '2px'
      },
      borderRadius: {
        DEFAULT: 'var(--console-radius-inner, 0.25rem)',
        md: 'var(--console-radius-inner, 0.375rem)',
        lg: 'var(--console-radius-control, 0.5rem)',
        xl: 'var(--console-radius-control, 0.75rem)',
        '2xl': 'var(--console-radius-card, 1rem)',
        '3xl': 'var(--console-radius-card, 1.5rem)',
        '4xl': 'var(--console-radius-card, 2rem)'
      }
    }
  },
  plugins: [({ addBase }) => addBase({ ":root": sourcesBrand.cssVariables })]
}
