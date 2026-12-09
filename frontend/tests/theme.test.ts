import { beforeEach, describe, expect, it } from 'vitest';
import { initTheme, useTheme } from '../src/lib/theme';

describe('theme state', () => {
  beforeEach(() => {
    const store = new Map<string, string>();
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        localStorage: {
          getItem: (k: string) => store.get(k) ?? null,
          setItem: (k: string, v: string) => {
            store.set(k, v);
          },
        },
      },
    });
  });

  it('defaults to light and toggles between light and dark', () => {
    expect(initTheme()).toBe('light');
    const { theme, isDark, toggleTheme, setTheme } = useTheme();
    expect(theme.value).toBe('light');
    expect(isDark.value).toBe(false);

    toggleTheme();
    expect(theme.value).toBe('dark');
    expect(isDark.value).toBe(true);
    expect(initTheme()).toBe('dark');

    setTheme('light');
    expect(theme.value).toBe('light');
    expect(isDark.value).toBe(false);
  });
});
