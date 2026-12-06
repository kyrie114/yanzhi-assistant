<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue';
import {
  activateModelConfig,
  createModelConfig,
  deleteModelConfig,
  listModelConfigs,
  testModelConnection,
  updateModelConfig,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type { ModelConfig, ModelKind, ModelProtocol, ProbeResult } from '../api/types';
import {
  activeConfigForKind,
  groupConfigsByKind,
  presetsForKind,
  protocolLabel,
  protocolRequiresApiKey,
  supportedProtocolsForKind,
} from '../lib/models';
import { parseOptionalInt } from '../lib/validate';

interface ModelCardState {
  kind: ModelKind;
  label: string;
  profiles: ModelConfig[];
  editingId: string;
  selectedPresetId: string;
  name: string;
  protocol: ModelProtocol;
  baseUrl: string;
  modelName: string;
  apiKey: string;
  savedApiKey: string;
  hasSavedKey: boolean;
  dimension: string | number;
  activateOnCreate: boolean;
  testing: boolean;
  saving: boolean;
  switchingId: string;
  confirmDeleteId: string;
  pendingActivateId: string;
  reindexPrompt: string;
  probe: ProbeResult | null;
  error: string;
  savedMsg: string;
}

const MODEL_DEFS: ReadonlyArray<{ kind: ModelKind; label: string }> = [
  { kind: 'chat', label: '对话模型' },
  { kind: 'embedding', label: '向量模型' },
  { kind: 'rerank', label: '重排模型' },
  { kind: 'vision', label: '视觉模型' },
];

const cards = reactive<Record<ModelKind, ModelCardState>>({
  chat: makeCard('chat', '对话模型'),
  embedding: makeCard('embedding', '向量模型'),
  rerank: makeCard('rerank', '重排模型'),
  vision: makeCard('vision', '视觉模型'),
});

const loading = ref(true);
const memoryMode = ref(false);
const loadError = ref('');

function makeCard(kind: ModelKind, label: string): ModelCardState {
  return {
    kind,
    label,
    profiles: [],
    editingId: '',
    selectedPresetId: '',
    name: '',
    protocol: 'openai',
    baseUrl: '',
    modelName: '',
    apiKey: '',
    savedApiKey: '',
    hasSavedKey: false,
    dimension: kind === 'embedding' ? '1024' : '',
    activateOnCreate: true,
    testing: false,
    saving: false,
    switchingId: '',
    confirmDeleteId: '',
    pendingActivateId: '',
    reindexPrompt: '',
    probe: null,
    error: '',
    savedMsg: '',
  };
}

function loadDraftFromProfile(card: ModelCardState, cfg: ModelConfig): void {
  card.editingId = cfg.id;
  card.selectedPresetId = '';
  card.name = cfg.name;
  card.protocol = cfg.protocol;
  card.baseUrl = cfg.baseUrl;
  card.modelName = cfg.modelName;
  card.savedApiKey = cfg.apiKey;
  card.hasSavedKey = cfg.hasApiKey;
  card.apiKey = '';
  if (cfg.kind === 'embedding' && cfg.dimension !== null) {
    card.dimension = String(cfg.dimension);
  }
}

function startNewProfile(card: ModelCardState): void {
  card.editingId = '';
  card.selectedPresetId = '';
  card.name = '';
  card.protocol = supportedProtocolsForKind(card.kind)[0] ?? 'openai';
  card.baseUrl = '';
  card.modelName = '';
  card.apiKey = '';
  card.savedApiKey = '';
  card.hasSavedKey = false;
  card.dimension = card.kind === 'embedding' ? '1024' : '';
  card.activateOnCreate = card.profiles.length === 0;
  card.error = '';
  card.savedMsg = '';
  card.probe = null;
  card.reindexPrompt = '';
  card.pendingActivateId = '';
}

function syncCards(items: ReadonlyArray<ModelConfig>, focusIdByKind?: Partial<Record<ModelKind, string>>): void {
  const grouped = groupConfigsByKind(items);
  for (const def of MODEL_DEFS) {
    const card = cards[def.kind];
    const list = grouped[def.kind];
    card.profiles = list;
    const desiredId = focusIdByKind?.[def.kind] ?? card.editingId;
    const match =
      (desiredId ? list.find((c) => c.id === desiredId) : undefined) ??
      list.find((c) => c.isActive) ??
      list[0];
    if (match) {
      loadDraftFromProfile(card, match);
    } else {
      startNewProfile(card);
    }
  }
}

async function reloadConfigs(focusIdByKind?: Partial<Record<ModelKind, string>>): Promise<void> {
  const items = await listModelConfigs();
  syncCards(items, focusIdByKind);
}

onMounted(async () => {
  loading.value = true;
  loadError.value = '';
  memoryMode.value = false;
  try {
    await reloadConfigs();
  } catch (err) {
    if (err instanceof ApiError && err.status === 404 && err.code === 'HTTP_404') {
      memoryMode.value = true;
    } else {
      loadError.value = err instanceof ApiError ? err.message : '加载模型配置失败';
    }
  } finally {
    loading.value = false;
  }
});

function activeProfile(card: ModelCardState): ModelConfig | null {
  return activeConfigForKind(card.profiles, card.kind);
}

function applyPreset(card: ModelCardState): void {
  const preset = presetsForKind(card.kind).find((p) => p.id === card.selectedPresetId);
  if (!preset) {
    return;
  }
  card.name = preset.name;
  card.protocol = preset.protocol;
  card.baseUrl = preset.baseUrl;
  card.modelName = preset.modelName;
  if (card.kind === 'embedding' && preset.dimension !== undefined) {
    card.dimension = String(preset.dimension);
  }
  card.probe = null;
  card.error = '';
}

function selectProfile(card: ModelCardState, cfg: ModelConfig): void {
  card.error = '';
  card.savedMsg = '';
  card.probe = null;
  card.reindexPrompt = '';
  card.pendingActivateId = '';
  loadDraftFromProfile(card, cfg);
}

function parseDimension(card: ModelCardState): { ok: true; value: number | null } | { ok: false; message: string } {
  if (card.kind !== 'embedding') {
    return { ok: true, value: null };
  }
  const res = parseOptionalInt(card.dimension, 1, 4096);
  if (!res.ok || res.value === null) {
    return { ok: false, message: '向量维度需要在 1 到 4096 之间' };
  }
  return { ok: true, value: res.value };
}

async function onTest(card: ModelCardState): Promise<void> {
  card.error = '';
  card.savedMsg = '';
  card.probe = null;

  const baseUrl = card.baseUrl.trim();
  const modelName = card.modelName.trim();
  if (!baseUrl || !modelName) {
    card.error = '请先填写 Base URL 和模型名称';
    return;
  }
  const dim = parseDimension(card);
  if (!dim.ok) {
    card.error = dim.message;
    return;
  }

  card.testing = true;
  try {
    card.probe = await testModelConnection(card.kind, {
      configId: card.editingId || undefined,
      protocol: card.protocol,
      baseUrl,
      modelName,
      apiKey: card.apiKey.trim(),
      dimension: dim.value,
    });
  } catch (err) {
    card.error = err instanceof ApiError ? err.message : '连接测试失败';
  } finally {
    card.testing = false;
  }
}

async function onSave(card: ModelCardState, confirmReindex = false): Promise<void> {
  card.error = '';
  card.savedMsg = '';
  if (!confirmReindex) {
    card.reindexPrompt = '';
    card.pendingActivateId = '';
  }

  const baseUrl = card.baseUrl.trim();
  const modelName = card.modelName.trim();
  if (!baseUrl || !modelName) {
    card.error = '地址和模型名不能为空';
    return;
  }
  const cleanName = card.name.trim() || modelName;
  const cleanKey = card.apiKey.trim();
  const needsKey = protocolRequiresApiKey(card.protocol);
  if (needsKey && !cleanKey && !(card.editingId && card.hasSavedKey)) {
    card.error = '首次配置请填写 API Key';
    return;
  }
  const dim = parseDimension(card);
  if (!dim.ok) {
    card.error = dim.message;
    return;
  }

  card.saving = true;
  try {
    let saved: ModelConfig;
    if (card.editingId) {
      saved = await updateModelConfig(card.editingId, {
        name: cleanName,
        protocol: card.protocol,
        baseUrl,
        modelName,
        apiKey: cleanKey || undefined,
        dimension: dim.value,
        confirmReindex,
      });
    } else {
      saved = await createModelConfig(card.kind, {
        name: cleanName,
        protocol: card.protocol,
        baseUrl,
        modelName,
        apiKey: cleanKey || undefined,
        dimension: dim.value,
        isActive: card.profiles.length === 0 ? true : card.activateOnCreate,
        confirmReindex,
      });
    }
    await reloadConfigs({ [card.kind]: saved.id });
    card.reindexPrompt = '';
    card.savedMsg = confirmReindex ? '配置已保存并触发重建向量索引' : '模型配置已保存';
  } catch (err) {
    if (err instanceof ApiError && err.status === 409 && err.code === 'REINDEX_CONFIRMATION_REQUIRED') {
      card.reindexPrompt = err.message;
    } else {
      card.error = err instanceof ApiError ? err.message : '保存模型配置失败';
    }
  } finally {
    card.saving = false;
  }
}

async function onActivate(card: ModelCardState, id: string, confirmReindex = false): Promise<void> {
  card.error = '';
  card.savedMsg = '';
  if (!confirmReindex) {
    card.reindexPrompt = '';
    card.pendingActivateId = '';
  }
  card.switchingId = id;
  try {
    const activated = await activateModelConfig(id, confirmReindex);
    await reloadConfigs({ [card.kind]: activated.id });
    card.reindexPrompt = '';
    card.pendingActivateId = '';
    card.savedMsg = confirmReindex
      ? `已切换至「${activated.name}」并触发重建向量索引`
      : `已切换生效模型为「${activated.name}」`;
  } catch (err) {
    if (err instanceof ApiError && err.status === 409 && err.code === 'REINDEX_CONFIRMATION_REQUIRED') {
      card.pendingActivateId = id;
      card.reindexPrompt = err.message;
    } else {
      card.error = err instanceof ApiError ? err.message : '切换模型配置失败';
    }
  } finally {
    card.switchingId = '';
  }
}

async function onDelete(card: ModelCardState, id: string): Promise<void> {
  card.error = '';
  card.savedMsg = '';
  card.switchingId = id;
  try {
    await deleteModelConfig(id);
    card.confirmDeleteId = '';
    await reloadConfigs();
    card.savedMsg = '已删除模型配置';
  } catch (err) {
    card.error = err instanceof ApiError ? err.message : '删除模型配置失败';
  } finally {
    card.switchingId = '';
  }
}
</script>

<template>
  <div>
    <div class="page-head">
      <h1 class="page-title">模型服务配置</h1>
    </div>

    <div v-if="loading" class="card muted">正在加载模型配置…</div>
    <div v-else-if="memoryMode" class="alert alert-warn">
      当前运行在内存模式，未提供模型配置接口
    </div>
    <div v-else-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <div v-else class="grid-2">
      <section v-for="def in MODEL_DEFS" :key="def.kind" class="card">
        <div class="form-inline" style="justify-content: space-between; margin-bottom: 12px; gap: 8px; flex-wrap: wrap">
          <h2 class="card-title" style="margin: 0">{{ cards[def.kind].label }}（{{ def.kind }}）</h2>
          <div class="form-inline" style="gap: 6px">
            <span v-if="activeProfile(cards[def.kind])?.hasApiKey" class="badge badge-success">
              已配置 {{ activeProfile(cards[def.kind])?.apiKey }}
            </span>
            <span v-else-if="activeProfile(cards[def.kind])" class="badge badge-success">
              已启用（免密钥）
            </span>
            <span v-else class="badge">未配置</span>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="cards[def.kind].saving"
              @click="startNewProfile(cards[def.kind])"
            >
              + 新增配置
            </button>
          </div>
        </div>

        <div
          v-if="cards[def.kind].profiles.length > 0"
          style="display: flex; flex-direction: column; gap: 6px; margin-bottom: 12px"
        >
          <div
            v-for="cfg in cards[def.kind].profiles"
            :key="cfg.id"
            class="form-inline"
            style="
              justify-content: space-between;
              gap: 8px;
              padding: 8px 10px;
              border: 1px solid var(--border);
              border-radius: 6px;
              flex-wrap: wrap;
            "
            :style="
              cfg.id === cards[def.kind].editingId
                ? { borderColor: 'var(--primary)', background: 'var(--bg-subtle, rgba(59,130,246,0.06))' }
                : undefined
            "
          >
            <div style="min-width: 0; flex: 1">
              <div class="form-inline" style="gap: 6px; flex-wrap: wrap">
                <strong>{{ cfg.name }}</strong>
                <span class="badge">{{ protocolLabel(cfg.protocol) }}</span>
                <span v-if="cfg.isActive" class="badge badge-success">生效中</span>
              </div>
              <div class="muted" style="font-size: 12px; margin-top: 2px; word-break: break-all">
                {{ cfg.modelName }} · {{ cfg.hasApiKey ? cfg.apiKey : '免密钥' }}
              </div>
            </div>
            <div class="form-inline" style="gap: 6px">
              <button
                v-if="!cfg.isActive"
                type="button"
                class="btn btn-sm btn-primary"
                :disabled="cards[def.kind].switchingId === cfg.id || cards[def.kind].saving"
                @click="onActivate(cards[def.kind], cfg.id, false)"
              >
                启用
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :disabled="cards[def.kind].saving"
                @click="selectProfile(cards[def.kind], cfg)"
              >
                编辑
              </button>
              <template v-if="cards[def.kind].confirmDeleteId === cfg.id">
                <button
                  type="button"
                  class="btn btn-danger btn-sm"
                  :disabled="cards[def.kind].switchingId === cfg.id"
                  @click="onDelete(cards[def.kind], cfg.id)"
                >
                  确认删除
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  @click="cards[def.kind].confirmDeleteId = ''"
                >
                  取消
                </button>
              </template>
              <button
                v-else
                type="button"
                class="btn btn-danger-outline btn-sm"
                :disabled="cards[def.kind].saving"
                @click="cards[def.kind].confirmDeleteId = cfg.id"
              >
                删除
              </button>
            </div>
          </div>
        </div>

        <div v-if="cards[def.kind].error" class="alert alert-error">{{ cards[def.kind].error }}</div>
        <div v-if="cards[def.kind].savedMsg" class="alert alert-success">{{ cards[def.kind].savedMsg }}</div>

        <div
          v-if="cards[def.kind].probe"
          class="alert"
          :class="cards[def.kind].probe?.result === 'ok' ? 'alert-success' : 'alert-error'"
        >
          测试结果：{{ cards[def.kind].probe?.result }} · {{ cards[def.kind].probe?.message }}（耗时
          {{ cards[def.kind].probe?.elapsedMs }} ms）
        </div>

        <div v-if="cards[def.kind].reindexPrompt" class="alert alert-warn">
          <div style="margin-bottom: 8px">{{ cards[def.kind].reindexPrompt }}</div>
          <div class="form-inline">
            <button
              v-if="cards[def.kind].pendingActivateId"
              type="button"
              class="btn btn-danger btn-sm"
              :disabled="Boolean(cards[def.kind].switchingId)"
              @click="onActivate(cards[def.kind], cards[def.kind].pendingActivateId, true)"
            >
              确认重建索引并切换
            </button>
            <button
              v-else
              type="button"
              class="btn btn-danger btn-sm"
              :disabled="cards[def.kind].saving"
              @click="onSave(cards[def.kind], true)"
            >
              确认重建索引并保存
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="cards[def.kind].saving || Boolean(cards[def.kind].switchingId)"
              @click="
                cards[def.kind].reindexPrompt = '';
                cards[def.kind].pendingActivateId = '';
              "
            >
              取消
            </button>
          </div>
        </div>

        <form @submit.prevent="onSave(cards[def.kind], false)">
          <div class="form-row">
            <label :for="`preset-${def.kind}`">快捷厂商预设</label>
            <select
              :id="`preset-${def.kind}`"
              v-model="cards[def.kind].selectedPresetId"
              class="select"
              :disabled="cards[def.kind].saving"
              @change="applyPreset(cards[def.kind])"
            >
              <option value="">自定义配置…</option>
              <option v-for="p in presetsForKind(def.kind)" :key="p.id" :value="p.id">
                {{ p.label }}
              </option>
            </select>
          </div>

          <div class="form-inline" style="gap: 10px">
            <div class="form-row" style="flex: 1">
              <label :for="`name-${def.kind}`">配置名称</label>
              <input
                :id="`name-${def.kind}`"
                v-model="cards[def.kind].name"
                class="input"
                maxlength="80"
                placeholder="例如：DeepSeek / Claude / 本地 Ollama"
                :disabled="cards[def.kind].saving"
              />
            </div>

            <div class="form-row" style="flex: 1">
              <label :for="`protocol-${def.kind}`">协议类型</label>
              <select
                :id="`protocol-${def.kind}`"
                v-model="cards[def.kind].protocol"
                class="select"
                :disabled="cards[def.kind].saving"
              >
                <option v-for="proto in supportedProtocolsForKind(def.kind)" :key="proto" :value="proto">
                  {{ protocolLabel(proto) }}
                </option>
              </select>
            </div>
          </div>

          <div class="form-row">
            <label :for="`base-${def.kind}`">Base URL</label>
            <input
              :id="`base-${def.kind}`"
              v-model="cards[def.kind].baseUrl"
              class="input"
              placeholder="https://api.example.com/v1"
              :disabled="cards[def.kind].saving"
            />
          </div>

          <div class="form-row">
            <label :for="`model-${def.kind}`">模型名称</label>
            <input
              :id="`model-${def.kind}`"
              v-model="cards[def.kind].modelName"
              class="input"
              placeholder="例如 gpt-4o-mini / claude-sonnet-4-20250514 / gemini-2.5-flash"
              :disabled="cards[def.kind].saving"
            />
          </div>

          <div class="form-row">
            <label :for="`key-${def.kind}`">API Key</label>
            <input
              :id="`key-${def.kind}`"
              v-model="cards[def.kind].apiKey"
              class="input"
              type="password"
              :placeholder="
                cards[def.kind].editingId && cards[def.kind].hasSavedKey
                  ? `已保存密钥 ${cards[def.kind].savedApiKey}，留空则不修改`
                  : protocolRequiresApiKey(cards[def.kind].protocol)
                    ? '请输入 API Key'
                    : '本地 Ollama 可留空；填写则按密钥校验'
              "
              :disabled="cards[def.kind].saving"
            />
          </div>

          <div v-if="def.kind === 'embedding'" class="form-row">
            <label :for="`dim-${def.kind}`">向量维度（1-4096）</label>
            <input
              :id="`dim-${def.kind}`"
              v-model="cards[def.kind].dimension"
              class="input"
              type="number"
              min="1"
              max="4096"
              :disabled="cards[def.kind].saving"
            />
          </div>

          <div v-if="!cards[def.kind].editingId && cards[def.kind].profiles.length > 0" class="form-row">
            <label class="form-inline" style="cursor: pointer">
              <input
                :id="`activate-${def.kind}`"
                v-model="cards[def.kind].activateOnCreate"
                type="checkbox"
                :disabled="cards[def.kind].saving"
              />
              <span>保存后立即设为当前生效模型</span>
            </label>
          </div>

          <div class="form-inline">
            <button
              type="button"
              class="btn"
              :disabled="cards[def.kind].testing || cards[def.kind].saving"
              @click="onTest(cards[def.kind])"
            >
              {{ cards[def.kind].testing ? '测试中…' : '测试连接' }}
            </button>
            <button
              type="submit"
              class="btn btn-primary"
              :disabled="cards[def.kind].saving"
            >
              {{ cards[def.kind].saving ? '保存中…' : cards[def.kind].editingId ? '保存修改' : '保存配置' }}
            </button>
          </div>
        </form>
      </section>
    </div>
  </div>
</template>
