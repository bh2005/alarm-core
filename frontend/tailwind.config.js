/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js}'],
  darkMode: 'class',
  theme: {
    extend: {
      fontFamily: {
        sans: ['Inter', 'ui-sans-serif', 'system-ui', '-apple-system', 'Segoe UI', 'sans-serif'],
      },
      colors: {
        // Brand blue used across the UI (ks-50 … ks-900).
        ks: {
          50:  '#eef2fb',
          100: '#d5e0f2',
          200: '#aabde4',
          300: '#6e93cf',
          400: '#3a69ba',
          500: '#1e4d9a',
          600: '#173b7a',
          700: '#122e5e',
          800: '#0d2046',
          900: '#071530',
        },
      },
    },
  },
  plugins: [],
}
