/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        // 主品牌色 - OxaPay 皇家蓝/交互蓝阶梯（取代旧 sub2api 青绿）
        primary: {
          50: '#eef4ff',
          100: '#dde8ff',
          200: '#c2d5ff',
          300: '#98b9ff',
          400: '#4b90f1',
          500: '#3478f6',
          600: '#1a34c2',
          700: '#162ca3',
          800: '#152582',
          900: '#121e63',
          950: '#0b123d'
        },
        // 辅助中性色 - 对齐 OxaPay 中性冷灰/紫黑阶梯
        accent: {
          50: '#f7f9fc',
          100: '#ebedf1',
          200: '#d5dbe6',
          300: '#a2a5b5',
          400: '#7f8297',
          500: '#565772',
          600: '#323347',
          700: '#1e1e2c',
          800: '#151520',
          900: '#12121c',
          950: '#000000'
        },
        // 深色模式中性紫黑阶梯（与 OxaPay #000 / #12121c / #151520 / #1e1e2c 完全对齐）
        dark: {
          50: '#f7f9fc',
          100: '#ebedf1',
          200: '#d5dbe6',
          300: '#a2a5b5',
          400: '#7f8297',
          500: '#565772',
          600: '#323347',
          700: '#1e1e2c',
          800: '#151520',
          900: '#12121c',
          950: '#000000'
        }
      },
      fontFamily: {
        sans: [
          'SF Pro Display',
          'SF Pro Text',
          'Inter',
          'Helvetica',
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
        dropdown: '0 10px 24px rgba(0, 0, 0, 0.09)',
        glow: '0 0 20px rgba(52, 120, 246, 0.22)',
        'glow-lg': '0 0 36px rgba(26, 52, 194, 0.28)',
        card: '0 1px 3px rgba(18, 21, 55, 0.04)',
        'card-hover': '0 10px 28px rgba(18, 21, 55, 0.08)',
        'inner-glow': 'inset 0 1px 0 rgba(255, 255, 255, 0.08)'
      },
      backgroundImage: {
        'gradient-radial': 'radial-gradient(var(--tw-gradient-stops))',
        'gradient-primary': 'linear-gradient(135deg, #3478f6 0%, #1a34c2 100%)',
        'gradient-dark': 'linear-gradient(135deg, #1e1e2c 0%, #151520 100%)',
        'gradient-glass':
          'linear-gradient(135deg, rgba(255,255,255,0.1) 0%, rgba(255,255,255,0.05) 100%)',
        'mesh-gradient':
          'radial-gradient(at 40% 20%, rgba(52, 120, 246, 0.10) 0px, transparent 50%), radial-gradient(at 80% 0%, rgba(26, 52, 194, 0.08) 0px, transparent 50%), radial-gradient(at 0% 50%, rgba(75, 144, 241, 0.07) 0px, transparent 50%)'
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
          '0%': { boxShadow: '0 0 20px rgba(20, 184, 166, 0.25)' },
          '100%': { boxShadow: '0 0 30px rgba(20, 184, 166, 0.4)' }
        }
      },
      backdropBlur: {
        xs: '2px'
      },
      borderRadius: {
        '4xl': '2rem'
      }
    }
  },
  plugins: []
}
