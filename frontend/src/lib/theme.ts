import { computed, ref } from 'vue';

export type ThemeMode = 'light' | 'dark';

const STORAGE_KEY = 'yanzhi_theme';
const currentTheme = ref<ThemeMode>('light');

function readStoredTheme(): ThemeMode {
  if (typeof window === 'undefined') {
    return 'light';
  }
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    return raw === 'dark' ? 'dark' : 'light';
  } catch {
    return 'light';
  }
}

function applyTheme(mode: ThemeMode): void {
  currentTheme.value = mode;
  if (typeof document !== 'undefined') {
    document.documentElement.setAttribute('data-theme', mode);
  }
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(STORAGE_KEY, mode);
    } catch {
      // Ignore storage quota / privacy mode errors
    }
  }
}

export function initTheme(): ThemeMode {
  const mode = readStoredTheme();
  applyTheme(mode);
  return mode;
}

export function useTheme() {
  const isDark = computed(() => currentTheme.value === 'dark');

  function setTheme(mode: ThemeMode): void {
    applyTheme(mode);
  }

  function toggleTheme(): void {
    applyTheme(currentTheme.value === 'dark' ? 'light' : 'dark');
  }

  return {
    theme: currentTheme,
    isDark,
    setTheme,
    toggleTheme,
  };
}
