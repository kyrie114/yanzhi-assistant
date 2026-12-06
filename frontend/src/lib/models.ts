import type { ModelConfig, ModelKind, ModelProtocol } from '../api/types';

export const PROTOCOL_LABELS: Readonly<Record<ModelProtocol, string>> = {
  openai: 'OpenAI 兼容',
  anthropic: 'Anthropic (Claude)',
  gemini: 'Google Gemini',
  ollama: 'Ollama',
};

const KIND_PROTOCOLS: Readonly<Record<ModelKind, ReadonlyArray<ModelProtocol>>> = {
  chat: ['openai', 'anthropic', 'gemini', 'ollama'],
  vision: ['openai', 'anthropic', 'gemini', 'ollama'],
  embedding: ['openai', 'gemini', 'ollama'],
  rerank: ['openai'],
};

export function protocolLabel(protocol: ModelProtocol): string {
  return PROTOCOL_LABELS[protocol] ?? protocol;
}

export function supportedProtocolsForKind(kind: ModelKind): ReadonlyArray<ModelProtocol> {
  return KIND_PROTOCOLS[kind];
}

export function protocolRequiresApiKey(protocol: ModelProtocol): boolean {
  return protocol !== 'ollama';
}

export interface ModelPreset {
  id: string;
  kind: ModelKind;
  label: string;
  name: string;
  protocol: ModelProtocol;
  baseUrl: string;
  modelName: string;
  dimension?: number;
}

export const MODEL_PRESETS: ReadonlyArray<ModelPreset> = [
  {
    id: 'chat-openai',
    kind: 'chat',
    label: 'OpenAI · gpt-4o-mini',
    name: 'OpenAI GPT-4o mini',
    protocol: 'openai',
    baseUrl: 'https://api.openai.com/v1',
    modelName: 'gpt-4o-mini',
  },
  {
    id: 'chat-deepseek',
    kind: 'chat',
    label: 'DeepSeek · deepseek-chat',
    name: 'DeepSeek Chat',
    protocol: 'openai',
    baseUrl: 'https://api.deepseek.com/v1',
    modelName: 'deepseek-chat',
  },
  {
    id: 'chat-dashscope',
    kind: 'chat',
    label: '通义千问 DashScope · qwen-plus',
    name: '通义千问 Plus',
    protocol: 'openai',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    modelName: 'qwen-plus',
  },
  {
    id: 'chat-zhipu',
    kind: 'chat',
    label: '智谱 GLM · glm-4-plus',
    name: '智谱 GLM-4 Plus',
    protocol: 'openai',
    baseUrl: 'https://open.bigmodel.cn/api/paas/v4',
    modelName: 'glm-4-plus',
  },
  {
    id: 'chat-siliconflow',
    kind: 'chat',
    label: 'SiliconFlow · Qwen2.5-72B',
    name: 'SiliconFlow Qwen2.5',
    protocol: 'openai',
    baseUrl: 'https://api.siliconflow.cn/v1',
    modelName: 'Qwen/Qwen2.5-72B-Instruct',
  },
  {
    id: 'chat-anthropic',
    kind: 'chat',
    label: 'Anthropic · Claude Sonnet',
    name: 'Anthropic Claude',
    protocol: 'anthropic',
    baseUrl: 'https://api.anthropic.com',
    modelName: 'claude-sonnet-4-20250514',
  },
  {
    id: 'chat-gemini',
    kind: 'chat',
    label: 'Google Gemini · gemini-2.5-flash',
    name: 'Google Gemini Flash',
    protocol: 'gemini',
    baseUrl: 'https://generativelanguage.googleapis.com',
    modelName: 'gemini-2.5-flash',
  },
  {
    id: 'chat-ollama',
    kind: 'chat',
    label: 'Ollama 本地 · qwen2.5:7b',
    name: '本地 Ollama',
    protocol: 'ollama',
    baseUrl: 'http://localhost:11434',
    modelName: 'qwen2.5:7b',
  },
  {
    id: 'embedding-openai',
    kind: 'embedding',
    label: 'OpenAI · text-embedding-3-small (1536)',
    name: 'OpenAI Embedding Small',
    protocol: 'openai',
    baseUrl: 'https://api.openai.com/v1',
    modelName: 'text-embedding-3-small',
    dimension: 1536,
  },
  {
    id: 'embedding-siliconflow',
    kind: 'embedding',
    label: 'SiliconFlow · BAAI/bge-m3 (1024)',
    name: 'BGE-M3 (SiliconFlow)',
    protocol: 'openai',
    baseUrl: 'https://api.siliconflow.cn/v1',
    modelName: 'BAAI/bge-m3',
    dimension: 1024,
  },
  {
    id: 'embedding-dashscope',
    kind: 'embedding',
    label: '通义千问 · text-embedding-v3 (1024)',
    name: '通义向量 v3',
    protocol: 'openai',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    modelName: 'text-embedding-v3',
    dimension: 1024,
  },
  {
    id: 'embedding-gemini',
    kind: 'embedding',
    label: 'Google Gemini · text-embedding-004 (768)',
    name: 'Gemini Embedding',
    protocol: 'gemini',
    baseUrl: 'https://generativelanguage.googleapis.com',
    modelName: 'text-embedding-004',
    dimension: 768,
  },
  {
    id: 'embedding-ollama',
    kind: 'embedding',
    label: 'Ollama 本地 · nomic-embed-text (768)',
    name: 'Ollama Nomic Embed',
    protocol: 'ollama',
    baseUrl: 'http://localhost:11434',
    modelName: 'nomic-embed-text',
    dimension: 768,
  },
  {
    id: 'rerank-siliconflow',
    kind: 'rerank',
    label: 'SiliconFlow · BAAI/bge-reranker-v2-m3',
    name: 'BGE Reranker M3',
    protocol: 'openai',
    baseUrl: 'https://api.siliconflow.cn/v1',
    modelName: 'BAAI/bge-reranker-v2-m3',
  },
  {
    id: 'rerank-jina',
    kind: 'rerank',
    label: 'Jina AI · jina-reranker-v2',
    name: 'Jina Reranker v2',
    protocol: 'openai',
    baseUrl: 'https://api.jina.ai/v1',
    modelName: 'jina-reranker-v2-base-multilingual',
  },
  {
    id: 'vision-openai',
    kind: 'vision',
    label: 'OpenAI · gpt-4o-mini',
    name: 'OpenAI Vision',
    protocol: 'openai',
    baseUrl: 'https://api.openai.com/v1',
    modelName: 'gpt-4o-mini',
  },
  {
    id: 'vision-dashscope',
    kind: 'vision',
    label: '通义千问 VL · qwen-vl-plus',
    name: '通义千问 VL',
    protocol: 'openai',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    modelName: 'qwen-vl-plus',
  },
  {
    id: 'vision-anthropic',
    kind: 'vision',
    label: 'Anthropic · Claude Sonnet Vision',
    name: 'Claude Vision',
    protocol: 'anthropic',
    baseUrl: 'https://api.anthropic.com',
    modelName: 'claude-sonnet-4-20250514',
  },
  {
    id: 'vision-gemini',
    kind: 'vision',
    label: 'Google Gemini · gemini-2.5-flash',
    name: 'Gemini Vision',
    protocol: 'gemini',
    baseUrl: 'https://generativelanguage.googleapis.com',
    modelName: 'gemini-2.5-flash',
  },
  {
    id: 'vision-ollama',
    kind: 'vision',
    label: 'Ollama 本地 · qwen2.5vl:7b',
    name: 'Ollama Qwen2.5 VL',
    protocol: 'ollama',
    baseUrl: 'http://localhost:11434',
    modelName: 'qwen2.5vl:7b',
  },
];

export function presetsForKind(kind: ModelKind): ReadonlyArray<ModelPreset> {
  return MODEL_PRESETS.filter((p) => p.kind === kind);
}

export function groupConfigsByKind(configs: ReadonlyArray<ModelConfig>): Record<ModelKind, ModelConfig[]> {
  const out: Record<ModelKind, ModelConfig[]> = {
    chat: [],
    embedding: [],
    rerank: [],
    vision: [],
  };
  for (const cfg of configs) {
    out[cfg.kind].push(cfg);
  }
  for (const kind of Object.keys(out) as ModelKind[]) {
    out[kind].sort((a, b) => Number(b.isActive) - Number(a.isActive));
  }
  return out;
}

export function activeConfigForKind(configs: ReadonlyArray<ModelConfig>, kind: ModelKind): ModelConfig | null {
  return configs.find((c) => c.kind === kind && c.isActive) ?? null;
}
