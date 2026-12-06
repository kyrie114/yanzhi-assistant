import { describe, expect, it } from 'vitest';
import { parseModelConfig, parseModelConfigList } from '../src/api/types';
import {
  MODEL_PRESETS,
  activeConfigForKind,
  groupConfigsByKind,
  presetsForKind,
  protocolLabel,
  protocolRequiresApiKey,
  supportedProtocolsForKind,
} from '../src/lib/models';

describe('model configs & multi-protocol presets', () => {
  it('parses legacy single-row payloads with safe defaults', () => {
    const parsed = parseModelConfig({
      kind: 'chat',
      base_url: 'https://api.example.com/v1',
      model_name: 'gpt-4o-mini',
      api_key: '****1234',
      dimension: null,
    });
    expect(parsed.protocol).toBe('openai');
    expect(parsed.name).toBe('gpt-4o-mini');
    expect(parsed.isActive).toBe(true);
    expect(parsed.hasApiKey).toBe(true);
  });

  it('parses multi-profile payloads and groups active config first', () => {
    const list = parseModelConfigList({
      items: [
        {
          id: 'id-1',
          kind: 'chat',
          name: 'DeepSeek',
          protocol: 'openai',
          base_url: 'https://api.deepseek.com/v1',
          model_name: 'deepseek-chat',
          api_key: '****1111',
          has_api_key: true,
          dimension: null,
          is_active: false,
        },
        {
          id: 'id-2',
          kind: 'chat',
          name: 'Claude',
          protocol: 'anthropic',
          base_url: 'https://api.anthropic.com',
          model_name: 'claude-sonnet-4-20250514',
          api_key: '****2222',
          has_api_key: true,
          dimension: null,
          is_active: true,
        },
      ],
    });
    const grouped = groupConfigsByKind(list);
    expect(grouped.chat.map((c) => c.id)).toEqual(['id-2', 'id-1']);
    expect(activeConfigForKind(list, 'chat')?.name).toBe('Claude');
    expect(activeConfigForKind(list, 'embedding')).toBeNull();
  });

  it('enforces kind-to-protocol capabilities and presets consistency', () => {
    expect(supportedProtocolsForKind('chat')).toEqual(['openai', 'anthropic', 'gemini', 'ollama']);
    expect(supportedProtocolsForKind('embedding')).toEqual(['openai', 'gemini', 'ollama']);
    expect(supportedProtocolsForKind('rerank')).toEqual(['openai']);
    expect(protocolRequiresApiKey('ollama')).toBe(false);
    expect(protocolRequiresApiKey('anthropic')).toBe(true);
    expect(protocolLabel('gemini')).toBe('Google Gemini');

    expect(MODEL_PRESETS.length).toBeGreaterThan(10);
    for (const preset of MODEL_PRESETS) {
      expect(supportedProtocolsForKind(preset.kind)).toContain(preset.protocol);
      expect(preset.baseUrl.startsWith('http')).toBe(true);
      expect(preset.modelName.length).toBeGreaterThan(0);
      if (preset.kind === 'embedding') {
        expect(preset.dimension).toBeGreaterThanOrEqual(1);
        expect(preset.dimension).toBeLessThanOrEqual(4096);
      }
    }
    expect(presetsForKind('chat').some((p) => p.protocol === 'anthropic')).toBe(true);
  });
});
