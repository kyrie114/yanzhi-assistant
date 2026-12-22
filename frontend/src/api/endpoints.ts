import { buildFeedbackExportQuery, validateFeedbackPayload } from '../lib/feedback';
import { buildAdminLogsQuery, type AdminLogFilterInput } from '../lib/observe';
import {
  downloadFileBlob,
  openSSE,
  openSSEOrJSON,
  request,
  type ReadingTranslationResponse,
  type SSEConnection,
} from './http';
import {
  parseAdminLogPage,
  parseAPIKeyList,
  parseCreatedAPIKey,
  parseChunkDetail,
  parseChunkItem,
  parseChunkPage,
  parseChunkRevisionList,
  parseCitationExportResult,
  parseDoc,
  parseDocPage,
  parseDocumentNote,
  parseDocumentNoteResponse,
  parseEmailDispatchResult,
  parseFAQItem,
  parseFAQList,
  parseGraphEdgeDetail,
  parseGraphExtraction,
  parseGraphNodeDetail,
  parseGraphView,
  parseIngestProgress,
  parseSuggestedQuestions,
  parseHealthStatus,
  parseKB,
  parseKBList,
  parseLoginResult,
  parseMessageResult,
  parseChatModelOption,
  parseChatModelOptionList,
  parseModelConfig,
  parseModelConfigList,
  parseNoteDraft,
  parseNoteVersionList,
  parseProbeResult,
  parsePublicUser,
  parseRegisterResult,
  parseSyncRunResult,
  parseSyncSource,
  parseSyncSourceList,
  parseUserPreference,
  parseUserPreferenceList,
  parseQAFeedback,
  parseQASession,
  parseQASessionPage,
  parseReadingPage,
  parseResearchTask,
  parseResearchTaskList,
  parseTag,
  parseTagList,
  parseUnresolvedReferences,
  parseWikiGeneration,
  parseWikiPageDetail,
  parseWikiPageSummaryList,
  parseWikiPageVersionList,
  parseAPIKeyRecord,
  serializeScope,
  type AdminLogPage,
  type APIKeyRecord,
  type CreatedAPIKey,
  type ChunkDetail,
  type ChunkItem,
  type ChunkRevision,
  type CitationExportResult,
  type CitationStyle,
  type Doc,
  type DocumentNote,
  type EmailDispatchResult,
  type FAQItem,
  type GBTVersion,
  type GraphEdgeDetail,
  type GraphExtraction,
  type GraphNodeDetail,
  type GraphScope,
  type GraphView,
  type IngestProgress,
  type SuggestedQuestions,
  type HealthStatus,
  type KB,
  type LoginResult,
  type MessageResult,
  type ChatModelOption,
  type ModelConfig,
  type ModelKind,
  type ModelProtocol,
  type NoteDraft,
  type NoteSection,
  type NoteVersion,
  type PageResult,
  type ProbeResult,
  type PublicUser,
  type RegisterResult,
  type FeedbackRating,
  type FeedbackReason,
  type QAFeedback,
  type QAScope,
  type QASession,
  type ReadingPage,
  type ResearchTask,
  type SyncRunResult,
  type SyncSource,
  type Tag,
  type UserPreference,
  type UnresolvedReferences,
  type WikiGeneration,
  type WikiPageDetail,
  type WikiPageSummary,
  type WikiPageVersion,
} from './types';

function noop(): void {}

export function getHealth(): Promise<HealthStatus> {
  return request('/api/v1/health', parseHealthStatus, { skipAuth: true, skipAuthRedirect: true });
}

export function register(input: { email: string; name: string; password: string }): Promise<RegisterResult> {
  return request('/api/v1/auth/register', parseRegisterResult, {
    method: 'POST',
    body: input,
    skipAuth: true,
    skipAuthRedirect: true,
  });
}

export function resendEmailVerification(): Promise<EmailDispatchResult> {
  return request('/api/v1/auth/email-verifications', parseEmailDispatchResult, {
    method: 'POST',
  });
}

export function confirmEmailVerification(token: string): Promise<MessageResult> {
  return request('/api/v1/auth/email-verifications/confirm', parseMessageResult, {
    method: 'POST',
    body: { token },
    skipAuth: true,
    skipAuthRedirect: true,
  });
}

export function requestPasswordReset(email: string): Promise<MessageResult> {
  return request('/api/v1/auth/password-resets', parseMessageResult, {
    method: 'POST',
    body: { email },
    skipAuth: true,
    skipAuthRedirect: true,
  });
}

export function confirmPasswordReset(token: string, newPassword: string): Promise<MessageResult> {
  return request('/api/v1/auth/password-resets/confirm', parseMessageResult, {
    method: 'POST',
    body: { token, new_password: newPassword },
    skipAuth: true,
    skipAuthRedirect: true,
  });
}

export function login(input: { email: string; password: string }): Promise<LoginResult> {
  return request('/api/v1/auth/login', parseLoginResult, {
    method: 'POST',
    body: input,
    skipAuth: true,
    skipAuthRedirect: true,
  });
}

export function logout(): Promise<void> {
  return request('/api/v1/auth/logout', noop, {
    method: 'POST',
    skipAuthRedirect: true,
  });
}

export function changePassword(input: { oldPassword: string; newPassword: string }): Promise<void> {
  return request('/api/v1/auth/password', noop, {
    method: 'POST',
    body: {
      old_password: input.oldPassword,
      new_password: input.newPassword,
    },
  });
}

export function getMe(): Promise<PublicUser> {
  return request('/api/v1/me', parsePublicUser);
}

export function listKBs(): Promise<KB[]> {
  return request('/api/v1/kbs', parseKBList);
}

export function createKB(name: string): Promise<KB> {
  return request('/api/v1/kbs', parseKB, {
    method: 'POST',
    body: { name },
  });
}

export function getKB(kbId: string): Promise<KB> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}`, parseKB);
}

export function patchKBSettings(
  kbId: string,
  input: {
    answerInstruction: string | null;
    retrievalThreshold: number | null;
    graphEnabled: boolean;
  },
): Promise<KB> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/settings`, parseKB, {
    method: 'PATCH',
    body: {
      answer_instruction: input.answerInstruction,
      retrieval_threshold: input.retrievalThreshold,
      graph_enabled: input.graphEnabled,
    },
  });
}

export function uploadDocument(
  kbId: string,
  input: {
    file: File;
    title: string;
    authors: string[];
    year: number | null;
    venue: string;
  },
): Promise<Doc> {
  const form = new FormData();
  form.append('file', input.file);
  form.append('title', input.title);
  if (input.authors.length > 0) {
    form.append('authors', JSON.stringify(input.authors));
  }
  if (input.year !== null) {
    form.append('year', String(input.year));
  }
  if (input.venue.trim()) {
    form.append('venue', input.venue.trim());
  }
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/documents`, parseDoc, {
    method: 'POST',
    body: form,
  });
}

export function importFile(
  kbId: string,
  input: {
    file: File;
    title?: string;
    relativePath?: string;
    folderBatchId?: string;
  },
): Promise<Doc> {
  const form = new FormData();
  form.append('file', input.file);
  if (input.title && input.title.trim()) {
    form.append('title', input.title.trim());
  }
  if (input.relativePath && input.relativePath.trim()) {
    form.append('relative_path', input.relativePath.trim());
  }
  if (input.folderBatchId && input.folderBatchId.trim()) {
    form.append('folder_batch_id', input.folderBatchId.trim());
  }
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/imports`, parseDoc, {
    method: 'POST',
    body: form,
  });
}

export function importURL(
  kbId: string,
  input: {
    url: string;
    title?: string;
  },
): Promise<Doc> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/imports`, parseDoc, {
    method: 'POST',
    body: {
      url: input.url.trim(),
      title: input.title?.trim() || undefined,
    },
  });
}

export function importText(
  kbId: string,
  input: {
    title: string;
    text: string;
  },
): Promise<Doc> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/imports`, parseDoc, {
    method: 'POST',
    body: {
      title: input.title.trim(),
      text: input.text,
    },
  });
}

export function listDocuments(params: {
  q?: string;
  kbId?: string;
  tagIds?: string[];
  page?: number;
  pageSize?: number;
}): Promise<PageResult<Doc>> {
  const query = new URLSearchParams();
  if (params.q && params.q.trim()) {
    query.set('q', params.q.trim());
  }
  if (params.kbId) {
    query.set('kb_id', params.kbId);
  }
  for (const tagId of params.tagIds ?? []) {
    query.append('tag_id', tagId);
  }
  if (params.page && params.page > 0) {
    query.set('page', String(params.page));
  }
  if (params.pageSize && params.pageSize > 0) {
    query.set('page_size', String(params.pageSize));
  }
  const qs = query.toString();
  return request(qs ? `/api/v1/documents?${qs}` : '/api/v1/documents', parseDocPage);
}

export function getDocument(docId: string): Promise<Doc> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}`, parseDoc);
}

export function patchDocument(
  docId: string,
  input: {
    title: string;
    authors: string[];
    year: number | null;
    venue: string | null;
    volume: string | null;
    issue: string | null;
    pages: string | null;
    doi: string | null;
    extraMeta?: Record<string, string>;
  },
): Promise<Doc> {
  const body: Record<string, unknown> = {
    title: input.title,
    authors: input.authors,
    year: input.year,
    venue: input.venue,
    volume: input.volume,
    issue: input.issue,
    pages: input.pages,
    doi: input.doi,
  };
  if (input.extraMeta !== undefined) {
    body.extra_meta = input.extraMeta;
  }
  return request(`/api/v1/documents/${encodeURIComponent(docId)}`, parseDoc, {
    method: 'PATCH',
    body,
  });
}

export function exportCitations(input: {
  documentIds: string[];
  style: CitationStyle;
  gbtVersion?: GBTVersion;
}): Promise<CitationExportResult> {
  const body: Record<string, unknown> = {
    document_ids: input.documentIds,
    style: input.style,
  };
  if (input.style === 'gbt7714') {
    body.gbt_version = input.gbtVersion ?? '2025';
  }
  return request('/api/v1/citations/exports', parseCitationExportResult, {
    method: 'POST',
    body,
  });
}

export function deleteDocument(docId: string): Promise<void> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}`, noop, {
    method: 'DELETE',
  });
}

export function retryDocumentIngest(docId: string): Promise<void> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/retries`, noop, {
    method: 'POST',
  });
}

export function downloadDocumentFile(docId: string): Promise<{ blob: Blob; filename: string }> {
  return downloadFileBlob(`/api/v1/documents/${encodeURIComponent(docId)}/file`);
}

export function getDocumentPage(docId: string, page: number): Promise<ReadingPage> {
  return request(
    `/api/v1/documents/${encodeURIComponent(docId)}/pages/${encodeURIComponent(String(page))}`,
    parseReadingPage,
  );
}

export function startPageTranslation(
  docId: string,
  page: number,
  signal?: AbortSignal,
): Promise<ReadingTranslationResponse> {
  return openSSEOrJSON(
    `/api/v1/documents/${encodeURIComponent(docId)}/pages/${encodeURIComponent(String(page))}/translation`,
    { method: 'POST', signal },
  );
}

export function getSuggestedQuestions(
  scope: { kind: 'kb' | 'document'; id: string },
  asked = '',
): Promise<SuggestedQuestions> {
  const path =
    scope.kind === 'kb'
      ? `/api/v1/kbs/${encodeURIComponent(scope.id)}/suggested-questions`
      : `/api/v1/documents/${encodeURIComponent(scope.id)}/suggested-questions`;
  const query = asked.trim() ? `?asked=${encodeURIComponent(asked.trim())}` : '';
  return request(path + query, parseSuggestedQuestions);
}

export function getChunkDetail(docId: string, chunkId: string): Promise<ChunkDetail> {
  return request(
    `/api/v1/documents/${encodeURIComponent(docId)}/chunks/${encodeURIComponent(chunkId)}`,
    parseChunkDetail,
  );
}

export function listDocumentChunks(
  docId: string,
  page = 1,
  pageSize = 10,
): Promise<PageResult<ChunkItem>> {
  const qs = new URLSearchParams({
    page: String(page),
    page_size: String(pageSize),
  }).toString();
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/chunks?${qs}`, parseChunkPage);
}

export function patchDocumentChunk(
  docId: string,
  chunkId: string,
  text: string,
): Promise<ChunkItem> {
  return request(
    `/api/v1/documents/${encodeURIComponent(docId)}/chunks/${encodeURIComponent(chunkId)}`,
    parseChunkItem,
    { method: 'PATCH', body: { text } },
  );
}

export function listChunkRevisions(docId: string, chunkId: string): Promise<ChunkRevision[]> {
  return request(
    `/api/v1/documents/${encodeURIComponent(docId)}/chunks/${encodeURIComponent(chunkId)}/revisions`,
    parseChunkRevisionList,
  );
}

export function getDocumentNote(docId: string): Promise<DocumentNote | null> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/notes`, parseDocumentNoteResponse);
}

export function generateNoteDraft(docId: string): Promise<NoteDraft> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/notes/drafts`, parseNoteDraft, {
    method: 'POST',
  });
}

export function saveDocumentNote(docId: string, sections: NoteSection[]): Promise<DocumentNote> {
  const payload = sections.map((sec) => ({
    key: sec.key,
    title: sec.title,
    content: sec.content,
    citations: sec.citations.map((c) => ({
      chunk_id: c.chunkId,
      page_start: c.pageStart,
    })),
  }));
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/notes`, parseDocumentNote, {
    method: 'POST',
    body: { sections: payload },
  });
}

export function listNoteVersions(noteId: string): Promise<NoteVersion[]> {
  return request(`/api/v1/notes/${encodeURIComponent(noteId)}/versions`, parseNoteVersionList);
}

export interface FAQInput {
  question: string;
  answer: string;
  similar: string[];
  negative: string[];
}

export function listKBFAQs(kbId: string): Promise<FAQItem[]> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/faqs`, parseFAQList);
}

export function createKBFAQ(kbId: string, input: FAQInput): Promise<FAQItem> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/faqs`, parseFAQItem, {
    method: 'POST',
    body: input,
  });
}

export function updateFAQ(faqId: string, input: FAQInput): Promise<FAQItem> {
  return request(`/api/v1/faqs/${encodeURIComponent(faqId)}`, parseFAQItem, {
    method: 'PUT',
    body: input,
  });
}

export function deleteFAQ(faqId: string): Promise<void> {
  return request(`/api/v1/faqs/${encodeURIComponent(faqId)}`, noop, {
    method: 'DELETE',
  });
}

export function getGraph(scope: GraphScope): Promise<GraphView> {
  const query = new URLSearchParams();
  if (scope.kbId) {
    query.set('kb_id', scope.kbId);
  }
  for (const tagId of scope.tagIds ?? []) {
    query.append('tag_id', tagId);
  }
  const qs = query.toString();
  return request(qs ? `/api/v1/graph?${qs}` : '/api/v1/graph', parseGraphView);
}

export function getDocumentGraph(documentId: string): Promise<GraphView> {
  return request(`/api/v1/documents/${encodeURIComponent(documentId)}/graph`, parseGraphView);
}

export function getGraphNode(id: string): Promise<GraphNodeDetail> {
  return request(`/api/v1/graph/nodes/${encodeURIComponent(id)}`, parseGraphNodeDetail);
}

export function getGraphEdge(id: string): Promise<GraphEdgeDetail> {
  return request(`/api/v1/graph/edges/${encodeURIComponent(id)}`, parseGraphEdgeDetail);
}

export function getGraphExtraction(documentId: string): Promise<GraphExtraction> {
  return request(
    `/api/v1/documents/${encodeURIComponent(documentId)}/graph-extraction`,
    parseGraphExtraction,
  );
}

export function retryGraphExtraction(documentId: string): Promise<void> {
  return request(
    `/api/v1/documents/${encodeURIComponent(documentId)}/graph-extraction/retries`,
    noop,
    { method: 'POST' },
  );
}

export function getUnresolvedReferences(documentId: string): Promise<UnresolvedReferences> {
  return request(
    `/api/v1/documents/${encodeURIComponent(documentId)}/unresolved-references`,
    parseUnresolvedReferences,
  );
}

export function listTags(): Promise<Tag[]> {
  return request('/api/v1/tags', parseTagList);
}

export function createTag(name: string): Promise<Tag> {
  return request('/api/v1/tags', parseTag, {
    method: 'POST',
    body: { name },
  });
}

export function patchTag(tagId: string, name: string): Promise<Tag> {
  return request(`/api/v1/tags/${encodeURIComponent(tagId)}`, parseTag, {
    method: 'PATCH',
    body: { name },
  });
}

export function deleteTag(tagId: string): Promise<void> {
  return request(`/api/v1/tags/${encodeURIComponent(tagId)}`, noop, {
    method: 'DELETE',
  });
}

export function putDocumentTags(docId: string, tagIds: string[]): Promise<Doc> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/tags`, parseDoc, {
    method: 'PUT',
    body: { tag_ids: tagIds },
  });
}

export function createQASession(title = ''): Promise<QASession> {
  return request('/api/v1/qa/sessions', parseQASession, {
    method: 'POST',
    body: { title },
  });
}

export function listQASessions(page = 1, pageSize = 50): Promise<PageResult<QASession>> {
  const qs = new URLSearchParams({
    page: String(page),
    page_size: String(pageSize),
  }).toString();
  return request(`/api/v1/qa/sessions?${qs}`, parseQASessionPage);
}

export function getQASession(sessionId: string): Promise<QASession> {
  return request(`/api/v1/qa/sessions/${encodeURIComponent(sessionId)}`, parseQASession);
}

export function patchQASession(sessionId: string, title: string): Promise<QASession> {
  return request(`/api/v1/qa/sessions/${encodeURIComponent(sessionId)}`, parseQASession, {
    method: 'PATCH',
    body: { title },
  });
}

export function deleteQASession(sessionId: string): Promise<void> {
  return request(`/api/v1/qa/sessions/${encodeURIComponent(sessionId)}`, noop, {
    method: 'DELETE',
  });
}

export function putTurnFeedback(
  turnId: string,
  input: { rating: FeedbackRating; reason?: FeedbackReason | '' },
): Promise<QAFeedback> {
  return request(`/api/v1/qa/turns/${encodeURIComponent(turnId)}/feedback`, parseQAFeedback, {
    method: 'PUT',
    body: validateFeedbackPayload(input.rating, input.reason ?? ''),
  });
}

export function startQATurnStream(
  sessionId: string,
  input: { question: string; scope: QAScope; webSearch?: boolean },
  signal?: AbortSignal,
): Promise<SSEConnection> {
  return openSSE(`/api/v1/qa/sessions/${encodeURIComponent(sessionId)}/turns`, {
    method: 'POST',
    body: {
      question: input.question,
      scope: serializeScope(input.scope),
      web_search: Boolean(input.webSearch),
    },
    signal,
  });
}

export function resumeQATurnStream(
  sessionId: string,
  turnId: string,
  afterSeq: number | null,
  signal?: AbortSignal,
): Promise<SSEConnection> {
  const qs = afterSeq !== null ? `?after=${afterSeq}` : '';
  return openSSE(
    `/api/v1/qa/sessions/${encodeURIComponent(sessionId)}/turns/${encodeURIComponent(turnId)}/stream${qs}`,
    { method: 'GET', signal },
  );
}

export function stopQASession(sessionId: string): Promise<void> {
  return request(`/api/v1/qa/sessions/${encodeURIComponent(sessionId)}/stop`, noop, {
    method: 'POST',
  });
}

export interface ModelConfigWriteInput {
  name?: string;
  protocol?: ModelProtocol;
  baseUrl: string;
  modelName: string;
  apiKey?: string;
  dimension?: number | null;
  isActive?: boolean;
  confirmReindex?: boolean;
}

function serializeModelWriteBody(input: ModelConfigWriteInput): Record<string, unknown> {
  const body: Record<string, unknown> = {
    base_url: input.baseUrl,
    model_name: input.modelName,
    confirm_reindex: Boolean(input.confirmReindex),
  };
  if (input.name !== undefined && input.name !== '') {
    body.name = input.name;
  }
  if (input.protocol !== undefined) {
    body.protocol = input.protocol;
  }
  if (input.apiKey !== undefined && input.apiKey !== '') {
    body.api_key = input.apiKey;
  }
  if (input.dimension !== undefined && input.dimension !== null) {
    body.dimension = input.dimension;
  }
  if (input.isActive !== undefined) {
    body.is_active = input.isActive;
  }
  return body;
}

export function listModelConfigs(): Promise<ModelConfig[]> {
  return request('/api/v1/admin/model-configs', parseModelConfigList);
}

export function listQAChatModels(): Promise<ChatModelOption[]> {
  return request('/api/v1/qa/models', parseChatModelOptionList);
}

export function activateQAChatModel(id: string): Promise<ChatModelOption> {
  return request(`/api/v1/qa/models/${encodeURIComponent(id)}/activate`, parseChatModelOption, {
    method: 'POST',
    body: {},
  });
}

export function createModelConfig(kind: ModelKind, input: ModelConfigWriteInput): Promise<ModelConfig> {
  return request(`/api/v1/admin/model-configs/${kind}`, parseModelConfig, {
    method: 'POST',
    body: serializeModelWriteBody(input),
  });
}

export function updateModelConfig(id: string, input: ModelConfigWriteInput): Promise<ModelConfig> {
  return request(`/api/v1/admin/model-configs/items/${encodeURIComponent(id)}`, parseModelConfig, {
    method: 'PUT',
    body: serializeModelWriteBody(input),
  });
}

export function activateModelConfig(id: string, confirmReindex = false): Promise<ModelConfig> {
  return request(`/api/v1/admin/model-configs/items/${encodeURIComponent(id)}/activate`, parseModelConfig, {
    method: 'POST',
    body: { confirm_reindex: confirmReindex },
  });
}

export function deleteModelConfig(id: string): Promise<void> {
  return request(`/api/v1/admin/model-configs/items/${encodeURIComponent(id)}`, noop, {
    method: 'DELETE',
  });
}

export function saveModelConfig(
  kind: ModelKind,
  input: ModelConfigWriteInput,
): Promise<ModelConfig> {
  return request(`/api/v1/admin/model-configs/${kind}`, parseModelConfig, {
    method: 'PUT',
    body: serializeModelWriteBody(input),
  });
}

export function testModelConnection(
  kind: ModelKind,
  input: {
    configId?: string;
    protocol?: ModelProtocol;
    baseUrl: string;
    modelName: string;
    apiKey: string;
    dimension?: number | null;
  },
): Promise<ProbeResult> {
  return request(`/api/v1/admin/model-configs/${kind}/connection-tests`, parseProbeResult, {
    method: 'POST',
    body: {
      ...(input.configId ? { config_id: input.configId } : {}),
      ...(input.protocol ? { protocol: input.protocol } : {}),
      base_url: input.baseUrl,
      model_name: input.modelName,
      api_key: input.apiKey,
      dimension: input.dimension ?? 0,
    },
  });
}

export function getAdminLogs(filter: AdminLogFilterInput): Promise<AdminLogPage> {
  const qs = buildAdminLogsQuery(filter).toString();
  return request(`/api/v1/admin/logs?${qs}`, parseAdminLogPage);
}

export async function downloadAdminFeedbackCSV(filter?: {
  from?: string;
  to?: string;
}): Promise<string> {
  const qs = buildFeedbackExportQuery({ ...filter, format: 'csv' }).toString();
  const path = qs ? `/api/v1/admin/feedback/export?${qs}` : '/api/v1/admin/feedback/export';
  const { blob, filename } = await downloadFileBlob(path);
  const url = URL.createObjectURL(blob);
  const resolvedName = filename && filename !== 'document.pdf' ? filename : 'feedback-daily-summary.csv';
  const link = document.createElement('a');
  link.href = url;
  link.download = resolvedName;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
  return resolvedName;
}

export function getDocumentIngest(docId: string): Promise<IngestProgress> {
  return request(`/api/v1/documents/${encodeURIComponent(docId)}/ingest`, parseIngestProgress);
}

export function startWikiGeneration(kbId: string): Promise<WikiGeneration> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/wiki/generations`, parseWikiGeneration, {
    method: 'POST',
  });
}

export function getWikiGeneration(kbId: string, genId: string): Promise<WikiGeneration> {
  return request(
    `/api/v1/kbs/${encodeURIComponent(kbId)}/wiki/generations/${encodeURIComponent(genId)}`,
    parseWikiGeneration,
  );
}

export function listWikiPages(kbId: string): Promise<WikiPageSummary[]> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/wiki/pages`, parseWikiPageSummaryList);
}

export function getWikiPage(pageId: string): Promise<WikiPageDetail> {
  return request(`/api/v1/wiki/pages/${encodeURIComponent(pageId)}`, parseWikiPageDetail);
}

export interface WikiUpdatePayload {
  title: string;
  body: string;
  baseVersionId: string;
  chunkIds: string[];
}

export function updateWikiPage(pageId: string, input: WikiUpdatePayload): Promise<WikiPageDetail> {
  return request(`/api/v1/wiki/pages/${encodeURIComponent(pageId)}`, parseWikiPageDetail, {
    method: 'PUT',
    body: {
      title: input.title,
      body: input.body,
      base_version_id: input.baseVersionId,
      sources: input.chunkIds.map((id) => ({ chunk_id: id })),
    },
  });
}

export function listWikiVersions(pageId: string): Promise<WikiPageVersion[]> {
  return request(`/api/v1/wiki/pages/${encodeURIComponent(pageId)}/versions`, parseWikiPageVersionList);
}

export function restoreWikiVersion(pageId: string, versionId: string): Promise<WikiPageDetail> {
  return request(
    `/api/v1/wiki/pages/${encodeURIComponent(pageId)}/versions/${encodeURIComponent(versionId)}/restore`,
    parseWikiPageDetail,
    { method: 'POST' },
  );
}

export function createResearchTask(input: { question: string; scope: QAScope }): Promise<ResearchTask> {
  return request('/api/v1/research-tasks', parseResearchTask, {
    method: 'POST',
    body: {
      question: input.question,
      scope: serializeScope(input.scope),
    },
  });
}

export function listResearchTasks(): Promise<ResearchTask[]> {
  return request('/api/v1/research-tasks', parseResearchTaskList);
}

export function getResearchTask(taskId: string): Promise<ResearchTask> {
  return request(`/api/v1/research-tasks/${encodeURIComponent(taskId)}`, parseResearchTask);
}

export function openResearchEvents(taskId: string, signal?: AbortSignal): Promise<SSEConnection> {
  return openSSE(`/api/v1/research-tasks/${encodeURIComponent(taskId)}/events`, {
    method: 'GET',
    signal,
  });
}

export function stopResearchTask(taskId: string): Promise<void> {
  return request(`/api/v1/research-tasks/${encodeURIComponent(taskId)}/stop`, noop, {
    method: 'POST',
  });
}

export function listAPIKeys(): Promise<APIKeyRecord[]> {
  return request('/api/v1/api-keys', parseAPIKeyList);
}

export function createAPIKey(name: string): Promise<CreatedAPIKey> {
  return request('/api/v1/api-keys', parseCreatedAPIKey, {
    method: 'POST',
    body: { name },
  });
}

export function revokeAPIKey(keyId: string): Promise<APIKeyRecord> {
  return request(`/api/v1/api-keys/${encodeURIComponent(keyId)}/revoke`, parseAPIKeyRecord, {
    method: 'POST',
  });
}

export function listSyncSources(kbId: string): Promise<SyncSource[]> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/sync-sources`, parseSyncSourceList);
}

export function createSyncSource(
  kbId: string,
  input: { kind: 'webpage' | 'rss'; url: string; title?: string },
): Promise<SyncSource> {
  return request(`/api/v1/kbs/${encodeURIComponent(kbId)}/sync-sources`, parseSyncSource, {
    method: 'POST',
    body: {
      kind: input.kind,
      url: input.url,
      title: input.title ?? '',
    },
  });
}

export function runSyncSource(sourceId: string): Promise<SyncRunResult> {
  return request(`/api/v1/sync-sources/${encodeURIComponent(sourceId)}/sync`, parseSyncRunResult, {
    method: 'POST',
  });
}

export function deleteSyncSource(sourceId: string): Promise<void> {
  return request(`/api/v1/sync-sources/${encodeURIComponent(sourceId)}`, noop, {
    method: 'DELETE',
  });
}

export function listPreferences(): Promise<UserPreference[]> {
  return request('/api/v1/preferences', parseUserPreferenceList);
}

export function createPreference(input: {
  kind: 'address' | 'language';
  value: string;
  sourceText?: string;
}): Promise<UserPreference> {
  return request('/api/v1/preferences', parseUserPreference, {
    method: 'POST',
    body: {
      kind: input.kind,
      value: input.value,
      ...(input.sourceText ? { source_text: input.sourceText } : {}),
    },
  });
}

export function confirmPreference(id: string): Promise<UserPreference> {
  return request(`/api/v1/preferences/${encodeURIComponent(id)}/confirm`, parseUserPreference, {
    method: 'POST',
  });
}

export function deletePreference(id: string): Promise<void> {
  return request(`/api/v1/preferences/${encodeURIComponent(id)}`, noop, {
    method: 'DELETE',
  });
}
