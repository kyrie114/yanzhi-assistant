<script setup lang="ts">
import { computed, ref } from 'vue';
import { RouterLink } from 'vue-router';
import { importFile, importText, importURL, uploadDocument } from '../../api/endpoints';
import { ApiError } from '../../api/http';
import {
  deriveTitleFromFileName,
  summarizeFolderImport,
  SUPPORTED_IMPORT_ACCEPT,
  validateImportFile,
  type FolderImportOutcome,
} from '../../lib/imports';
import { parseOptionalInt } from '../../lib/validate';

const props = defineProps<{
  kbId: string;
}>();

const emit = defineEmits<{
  imported: [];
}>();

type ImportTab = 'file' | 'folder' | 'url' | 'text';
const importTab = ref<ImportTab>('file');

const fileInput = ref<HTMLInputElement | null>(null);
const selectedFile = ref<File | null>(null);
const uploadTitle = ref('');
const uploadAuthors = ref('');
const uploadYear = ref<string | number>('');
const uploadVenue = ref('');
const uploading = ref(false);
const uploadError = ref('');
const duplicateDocId = ref<string | null>(null);
const uploadSuccess = ref('');

const folderInput = ref<HTMLInputElement | null>(null);
const folderFiles = ref<File[]>([]);
const folderUploading = ref(false);
const folderOutcomes = ref<FolderImportOutcome[]>([]);

const importUrlValue = ref('');
const importUrlTitle = ref('');
const importUrlSubmitting = ref(false);

const manualTextTitle = ref('');
const manualTextBody = ref('');
const manualTextSubmitting = ref(false);

const selectedFileIsPDF = computed(
  () => selectedFile.value !== null && selectedFile.value.name.trim().toLowerCase().endsWith('.pdf'),
);

function onFileChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0] ?? null;
  selectedFile.value = file;
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  if (file && !uploadTitle.value.trim()) {
    uploadTitle.value = deriveTitleFromFileName(file.name);
  }
}

async function onUpload(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';

  const fileErr = validateImportFile(selectedFile.value);
  if (fileErr) {
    uploadError.value = fileErr;
    return;
  }
  const file = selectedFile.value;
  if (!file) {
    return;
  }

  const title = uploadTitle.value.trim();
  if (!title || Array.from(title).length > 500) {
    uploadError.value = '题名不能为空，且不超过 500 个字符';
    return;
  }

  const yearResult = parseOptionalInt(uploadYear.value, 0, 3000);
  if (!yearResult.ok) {
    uploadError.value = '年份需要是 0 到 3000 之间的整数';
    return;
  }

  const authors = uploadAuthors.value
    .split(/[,，]/)
    .map((s) => s.trim())
    .filter(Boolean);

  uploading.value = true;
  try {
    const created = selectedFileIsPDF.value
      ? await uploadDocument(props.kbId, {
          file,
          title,
          authors,
          year: yearResult.value,
          venue: uploadVenue.value,
        })
      : await importFile(props.kbId, {
          file,
          title,
        });
    uploadSuccess.value = `已提交资料「${created.title}」（当前状态：${created.status}）`;
    selectedFile.value = null;
    uploadTitle.value = '';
    uploadAuthors.value = '';
    uploadYear.value = '';
    uploadVenue.value = '';
    if (fileInput.value) {
      fileInput.value.value = '';
    }
    emit('imported');
  } catch (err) {
    if (err instanceof ApiError) {
      uploadError.value = err.message;
      if (err.code === 'DUPLICATE_DOCUMENT' && typeof err.details.document_id === 'string') {
        duplicateDocId.value = err.details.document_id;
      }
    } else {
      uploadError.value = '上传资料失败';
    }
  } finally {
    uploading.value = false;
  }
}

function onFolderChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  folderFiles.value = Array.from(input.files ?? []);
  folderOutcomes.value = [];
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
}

async function onFolderUpload(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  if (folderFiles.value.length === 0) {
    uploadError.value = '请先选择包含资料的文件夹';
    return;
  }
  folderUploading.value = true;
  const outcomes: FolderImportOutcome[] = [];
  const batchId = `folder-${Date.now()}`;
  try {
    for (const file of folderFiles.value) {
      const relPath =
        (file as File & { webkitRelativePath?: string }).webkitRelativePath?.trim() || file.name;
      const errMsg = validateImportFile(file);
      if (errMsg) {
        outcomes.push({ relativePath: relPath, ok: false, message: errMsg });
        continue;
      }
      try {
        const created = await importFile(props.kbId, {
          file,
          title: deriveTitleFromFileName(file.name),
          relativePath: relPath,
          folderBatchId: batchId,
        });
        outcomes.push({
          relativePath: relPath,
          ok: true,
          message: `已提交（${created.status}）`,
          documentId: created.id,
        });
      } catch (err) {
        const msg = err instanceof ApiError ? err.message : '导入失败';
        outcomes.push({ relativePath: relPath, ok: false, message: msg });
      }
    }
    folderOutcomes.value = outcomes;
    const summary = summarizeFolderImport(outcomes);
    uploadSuccess.value = `文件夹共 ${summary.total} 个文件：成功 ${summary.succeeded}，跳过/失败 ${summary.failed}`;
    if (summary.succeeded > 0) {
      emit('imported');
    }
    if (folderInput.value) {
      folderInput.value.value = '';
    }
    folderFiles.value = [];
  } finally {
    folderUploading.value = false;
  }
}

async function onImportURL(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  const url = importUrlValue.value.trim();
  if (!url) {
    uploadError.value = '请输入公开的 http:// 或 https:// 网页地址';
    return;
  }
  importUrlSubmitting.value = true;
  try {
    const created = await importURL(props.kbId, {
      url,
      title: importUrlTitle.value,
    });
    if (created.status === '失败' && created.failureReason) {
      uploadError.value = created.failureReason;
    } else {
      uploadSuccess.value = `已提交网页资料「${created.title}」（当前状态：${created.status}）`;
    }
    importUrlValue.value = '';
    importUrlTitle.value = '';
    emit('imported');
  } catch (err) {
    uploadError.value = err instanceof ApiError ? err.message : '网页导入失败';
  } finally {
    importUrlSubmitting.value = false;
  }
}

async function onImportText(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  const title = manualTextTitle.value.trim();
  const text = manualTextBody.value.trim();
  if (!title || Array.from(title).length > 500) {
    uploadError.value = '题名不能为空，且不超过 500 个字符';
    return;
  }
  if (!text) {
    uploadError.value = '请输入正文内容';
    return;
  }
  manualTextSubmitting.value = true;
  try {
    const created = await importText(props.kbId, { title, text });
    uploadSuccess.value = `已保存手工资料「${created.title}」（当前状态：${created.status}）`;
    manualTextTitle.value = '';
    manualTextBody.value = '';
    emit('imported');
  } catch (err) {
    if (err instanceof ApiError) {
      uploadError.value = err.message;
      if (err.code === 'DUPLICATE_DOCUMENT' && typeof err.details.document_id === 'string') {
        duplicateDocId.value = err.details.document_id;
      }
    } else {
      uploadError.value = '保存手工资料失败';
    }
  } finally {
    manualTextSubmitting.value = false;
  }
}
</script>

<template>
  <section class="card" style="margin-bottom: 0">
    <div class="page-head" style="margin-bottom: 12px">
      <h2 class="card-title" style="margin: 0">导入资料</h2>
      <div class="segmented" role="tablist" aria-label="导入方式">
        <button
          type="button"
          class="segmented-item"
          :class="{ active: importTab === 'file' }"
          @click="importTab = 'file'"
        >
          文件上传
        </button>
        <button
          type="button"
          class="segmented-item"
          :class="{ active: importTab === 'folder' }"
          @click="importTab = 'folder'"
        >
          文件夹
        </button>
        <button
          type="button"
          class="segmented-item"
          :class="{ active: importTab === 'url' }"
          @click="importTab = 'url'"
        >
          网页导入
        </button>
        <button
          type="button"
          class="segmented-item"
          :class="{ active: importTab === 'text' }"
          @click="importTab = 'text'"
        >
          手工录入
        </button>
      </div>
    </div>

    <p class="muted" style="margin: 0 0 12px">
      支持 PDF、Office、Markdown、网页、图片及录音（单文件上限 50 MB）。非 PDF 资料按「第 1 页」标注出处。
    </p>

    <div v-if="uploadError" class="alert alert-error">
      {{ uploadError }}
      <RouterLink v-if="duplicateDocId" :to="`/documents/${duplicateDocId}`" style="margin-left: 8px">
        查看已有资料
      </RouterLink>
    </div>
    <div v-if="uploadSuccess" class="alert alert-success">{{ uploadSuccess }}</div>

    <form v-if="importTab === 'file'" @submit.prevent="onUpload">
      <div class="form-row">
        <label for="pdf-file">选择文件（PDF / 文档 / 表格 / 图片 / 录音）</label>
        <div class="file-dropzone">
          <svg width="22" height="22" viewBox="0 0 24 24" fill="none" style="color: var(--primary)" aria-hidden="true">
            <path d="M12 16V5m0 0-4 4m4-4 4 4" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
            <path d="M4 16v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
          </svg>
          <span style="font-weight: 600; color: var(--text)">
            {{ selectedFile ? selectedFile.name : '点击选择或拖放科研资料文件' }}
          </span>
          <span class="muted">支持 PDF、Word、Markdown、TXT、图片与录音，上限 50 MB</span>
          <input
            id="pdf-file"
            ref="fileInput"
            class="file-drop-input"
            type="file"
            :accept="SUPPORTED_IMPORT_ACCEPT"
            :disabled="uploading"
            @change="onFileChange"
          />
        </div>
      </div>

      <div class="form-row">
        <label for="doc-title">题名（必填）</label>
        <input
          id="doc-title"
          v-model="uploadTitle"
          class="input"
          maxlength="500"
          placeholder="论文或资料标题"
          :disabled="uploading"
        />
      </div>

      <template v-if="selectedFileIsPDF">
        <div class="form-row">
          <label for="doc-authors">作者（可选，多个作者用逗号分隔）</label>
          <input
            id="doc-authors"
            v-model="uploadAuthors"
            class="input"
            placeholder="例如：张三, 李四"
            :disabled="uploading"
          />
        </div>

        <div class="form-inline">
          <div class="form-row" style="flex: 1; min-width: 120px">
            <label for="doc-year">年份（可选）</label>
            <input
              id="doc-year"
              v-model="uploadYear"
              class="input"
              type="number"
              min="0"
              max="3000"
              placeholder="2026"
              :disabled="uploading"
            />
          </div>

          <div class="form-row" style="flex: 2; min-width: 180px">
            <label for="doc-venue">期刊 / 会议（可选）</label>
            <input
              id="doc-venue"
              v-model="uploadVenue"
              class="input"
              placeholder="例如：ACL / NeurIPS"
              :disabled="uploading"
            />
          </div>
        </div>
      </template>

      <button type="submit" class="btn btn-primary" :disabled="uploading">
        {{ uploading ? '正在上传…' : '提交资料' }}
      </button>
    </form>

    <form v-else-if="importTab === 'folder'" @submit.prevent="onFolderUpload">
      <div class="form-row">
        <label for="folder-input">选择文件夹（保留相对路径，超 50 MB 文件将单独跳过）</label>
        <input
          id="folder-input"
          ref="folderInput"
          type="file"
          webkitdirectory
          multiple
          :disabled="folderUploading"
          @change="onFolderChange"
        />
      </div>
      <div v-if="folderFiles.length > 0" class="muted" style="margin-bottom: 10px">
        已选中 {{ folderFiles.length }} 个文件
      </div>
      <button type="submit" class="btn btn-primary" :disabled="folderUploading || folderFiles.length === 0">
        {{ folderUploading ? '正在批量导入…' : '开始导入文件夹' }}
      </button>
      <ul v-if="folderOutcomes.length > 0" style="margin-top: 10px; padding-left: 18px">
        <li
          v-for="item in folderOutcomes"
          :key="item.relativePath"
          :style="{ color: item.ok ? 'var(--text)' : 'var(--danger)' }"
        >
          <code>{{ item.relativePath }}</code> {{ item.message }}
        </li>
      </ul>
    </form>

    <form v-else-if="importTab === 'url'" @submit.prevent="onImportURL">
      <div class="form-row">
        <label for="import-url">公开网页地址（http:// 或 https://）</label>
        <input
          id="import-url"
          v-model="importUrlValue"
          class="input"
          type="url"
          placeholder="https://example.org/paper.html"
          :disabled="importUrlSubmitting"
        />
      </div>
      <div class="form-row">
        <label for="import-url-title">标题（可选，留空自动从地址提取）</label>
        <input
          id="import-url-title"
          v-model="importUrlTitle"
          class="input"
          maxlength="500"
          placeholder="网页资料标题"
          :disabled="importUrlSubmitting"
        />
      </div>
      <button type="submit" class="btn btn-primary" :disabled="importUrlSubmitting">
        {{ importUrlSubmitting ? '正在抓取…' : '抓取并导入网页' }}
      </button>
    </form>

    <form v-else @submit.prevent="onImportText">
      <div class="form-row">
        <label for="manual-title">资料题名（必填）</label>
        <input
          id="manual-title"
          v-model="manualTextTitle"
          class="input"
          maxlength="500"
          placeholder="例如：实验记录"
          :disabled="manualTextSubmitting"
        />
      </div>
      <div class="form-row">
        <label for="manual-body">手工录入正文（必填）</label>
        <textarea
          id="manual-body"
          v-model="manualTextBody"
          class="textarea"
          rows="5"
          placeholder="输入笔记、实验观察或摘录内容…"
          :disabled="manualTextSubmitting"
        />
      </div>
      <button type="submit" class="btn btn-primary" :disabled="manualTextSubmitting">
        {{ manualTextSubmitting ? '正在保存…' : '保存录入内容' }}
      </button>
    </form>
  </section>
</template>
