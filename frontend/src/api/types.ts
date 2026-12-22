import type { DocStatus } from '../lib/status';

export type UserRole = '注册用户' | '系统管理员';
export type GraphStatus = '待抽取' | '抽取中' | '已完成' | '失败';
export type AnswerKind = 'kb' | 'faq' | 'web' | 'smalltalk' | 'refused';
export type FeedbackRating = 'up' | 'down';
export type FeedbackReason =
  | 'wrong_citation'
  | 'off_topic'
  | 'incomplete'
  | 'wrong_relation'
  | 'other';
export type ModelKind = 'chat' | 'embedding' | 'rerank' | 'vision';

export type ModelProtocol = 'openai' | 'anthropic' | 'gemini' | 'ollama';
export type CitationStyle = 'bibtex' | 'gbt7714';
export type GBTVersion = '2025' | '2015';
type ProbeStatus = 'ok' | 'unauthorized' | 'unreachable';

export interface LoginResult {
  accessToken: string;
  tokenType: string;
  expiresIn: number;
  role: UserRole;
  emailVerified: boolean;
}

export interface PublicUser {
  id: string;
  email: string;
  name: string;
  role: UserRole;
  emailVerified: boolean;
  storageBytes: number;
}

export interface RegisterResult extends PublicUser {
  emailDispatched?: boolean;
  message?: string;
}

export interface EmailDispatchResult {
  alreadyVerified: boolean;
  emailDispatched: boolean;
  message: string;
}

export interface MessageResult {
  message: string;
}

export interface HealthStatus {
  status: string;
  docreader: string;
}

export interface Tag {
  id: string;
  name: string;
}

export interface KB {
  id: string;
  name: string;
  graphEnabled: boolean;
  answerInstruction: string | null;
  retrievalThreshold: number | null;
  documentCount: number;
  readyCount: number;
}

export interface Doc {
  id: string;
  kbId: string;
  sourceType: string;
  title: string;
  status: DocStatus;
  graphStatus: GraphStatus | null;
  year: number | null;
  authors: string[];
  tags: Tag[];
  failureReason: string | null;
  skippedPages: number[];
  relativePath: string | null;
  sourceUrl: string | null;
  venue: string | null;
  volume: string | null;
  issue: string | null;
  pages: string | null;
  doi: string | null;
  extraMeta: Record<string, string>;
  pageCount: number | null;
  hasPhysicalPages: boolean | null;
  manualRetryCount: number | null;
  sizeBytes: number | null;
  createdAt: string;
}

export interface PageResult<T> {
  items: T[];
  page: number;
  pageSize: number;
  total: number;
}

export interface ChunkDetail {
  text: string;
  pageStart: number;
  parentText: string;
}

export interface ChunkItem {
  id: string;
  text: string;
  pageStart: number;
  kind: string;
  versionNo: number;
  paragraphIndex: number;
}

export interface ChunkRevision {
  id: string;
  versionNo: number;
  text: string;
  createdAt: string;
}

export interface NoteCitation {
  chunkId: string;
  pageStart: number;
}

export interface NoteSection {
  key: string;
  title: string;
  content: string;
  citations: NoteCitation[];
}

export interface NoteDraft {
  documentId: string;
  title: string;
  sections: NoteSection[];
  segmented: boolean;
}

export interface DocumentNote {
  id: string;
  documentId: string;
  currentVersionId: string;
  versionNo: number;
  sections: NoteSection[];
  createdAt: string;
  updatedAt: string;
}

export interface NoteVersion {
  id: string;
  noteId: string;
  versionNo: number;
  sections: NoteSection[];
  createdAt: string;
}

export interface FAQItem {
  id: string;
  kbId: string;
  question: string;
  answer: string;
  similar: string[];
  negative: string[];
  createdAt: string;
  updatedAt: string;
}

export interface CitationMissing {
  documentId: string;
  title: string;
  fields: string[];
}

export interface CitationExportResult {
  missing: CitationMissing[];
  fileName: string;
  content: string;
}

export interface GraphScope {
  kbId?: string;
  tagIds?: string[];
}

export interface GraphNode {
  id: string;
  name: string;
  type: string;
  documentId: string | null;
}

export interface GraphEdge {
  id: string;
  type: string;
  source: string;
  target: string;
  suspended: boolean;
}

export interface GraphView {
  nodes: GraphNode[];
  edges: GraphEdge[];
  truncated: boolean;
}

export interface GraphSourcePage {
  documentId: string;
  title: string;
  pageStart: number;
}

export interface GraphNodeDetail {
  id: string;
  name: string;
  type: string;
  documentId: string | null;
  sources: GraphSourcePage[];
}

export interface GraphEvidence {
  documentId: string;
  chunkId: string;
  pageStart: number;
  sentence: string;
}

export interface GraphEdgeDetail {
  id: string;
  type: string;
  source: string;
  target: string;
  evidence: GraphEvidence[];
}

export interface GraphStage {
  name: string;
  status: string;
}

export interface GraphExtraction {
  graphStatus: GraphStatus | null;
  failureReason: string | null;
  manualRetryCount: number;
  stages: GraphStage[];
}

export type UnresolvedReferences = string[];

export type QAScope =
  | { type: 'all' }
  | { type: 'kb'; kbId: string }
  | { type: 'tags'; tagIds: string[] }
  | { type: 'documents'; documentIds: string[] };

export interface ExternalSource {
  alias?: string;
  title: string;
  url: string;
}

export interface Citation {
  chunkId: string | null;
  documentId: string | null;
  label: string;
  origin: string;
  graphSupplement: boolean;
}

export interface QAFeedback {
  turnId: string;
  rating: FeedbackRating;
  reason: FeedbackReason | '';
  updatedAt: string;
}

export interface QATurn {
  id: string;
  question: string;
  answer: string;
  answerKind: AnswerKind;
  rewritten: boolean;
  reranked: boolean;
  webSearch: boolean;
  createdAt: string;
  citations: Citation[];
  externalSources: ExternalSource[];
  feedback: QAFeedback | null;
}

export interface QASession {
  id: string;
  title: string;
  createdAt: string;
  updatedAt: string;
  turns: QATurn[];
}

export interface RetrievalItem {
  alias: string;
  origin?: string;
  chunkId: string;
  documentId: string;
  title: string;
  page: number;
  url?: string;
  label: string;
  graphSupplement: boolean;
}

export interface ModelConfig {
  id: string;
  kind: ModelKind;
  name: string;
  protocol: ModelProtocol;
  baseUrl: string;
  modelName: string;
  apiKey: string;
  hasApiKey: boolean;
  dimension: number | null;
  isActive: boolean;
  updatedAt?: string;
}

export interface ChatModelOption {
  id: string;
  name: string;
  protocol: ModelProtocol;
  modelName: string;
  isActive: boolean;
}

export interface ProbeResult {
  result: ProbeStatus;
  message: string;
  elapsedMs: number;
}

export interface ReadingPage {
  title: string;
  sourceType: string;
  page: number;
  pageCount: number;
  hasOriginalFile: boolean;
  sourceText: string;
  translation: string | null;
  cached: boolean;
}

export type AdminLogType = 'request' | 'ingest' | 'graph' | 'research' | 'model';

export interface AdminLogItem {
  id: string;
  type: AdminLogType;
  requestId: string;
  userId: string;
  method: string;
  path: string;
  kind: string;
  targetId: string;
  model: string;
  status: string;
  statusCode: number | null;
  elapsedMs: number | null;
  attempt: number | null;
  promptTokens: number | null;
  completionTokens: number | null;
  promptHash: string;
  summary: string;
  createdAt: string;
}

export interface AdminLogPage {
  items: AdminLogItem[];
  total: number;
  page: number;
  pageSize: number;
}

export interface IngestStage {
  name: string;
  status: string;
  startedAt: string | null;
  finishedAt: string | null;
}

export interface IngestProgress {
  documentId: string;
  documentStatus: string;
  attempt: number;
  manualRetryCount: number;
  heartbeatAt: string | null;
  stages: IngestStage[];
}

export interface WikiSourceRef {
  chunkId: string;
  documentId: string;
  pageStart: number;
  titleSnapshot: string;
}

export interface WikiLinkRef {
  id: string;
  slug: string;
  title: string;
}

export interface WikiPageSummary {
  id: string;
  kbId: string;
  slug: string;
  title: string;
  currentVersionId: string;
  versionNo: number;
  sourceCount: number;
  linkCount: number;
  backlinkCount: number;
  updatedAt: string;
}

export interface WikiPageDetail {
  id: string;
  kbId: string;
  slug: string;
  title: string;
  currentVersionId: string;
  versionNo: number;
  body: string;
  sources: WikiSourceRef[];
  outgoingLinks: WikiLinkRef[];
  backlinks: WikiLinkRef[];
  createdAt: string;
  updatedAt: string;
}

export interface WikiPageVersion {
  id: string;
  pageId: string;
  versionNo: number;
  body: string;
  sources: WikiSourceRef[];
  origin: string;
  createdAt: string;
}

export type WikiGenerationStatus = 'running' | 'succeeded' | 'failed';

export interface WikiGeneration {
  id: string;
  kbId: string;
  status: WikiGenerationStatus;
  totalPages: number;
  completedPages: number;
  errorMessage: string | null;
  createdAt: string;
  finishedAt: string | null;
}

export type ResearchStatus = 'running' | 'stopped' | 'failed' | 'completed';

export interface ResearchStepRef {
  alias: string;
  chunkId: string;
  documentId: string;
  pageId: string;
  title: string;
  pageStart: number;
  kind: string;
}

export interface ResearchStep {
  id: string;
  taskId: string;
  position: number;
  action: string;
  actionLabel: string;
  paramsSummary: Record<string, unknown>;
  resultRefs: ResearchStepRef[];
  status: string;
  startedAt: string;
  elapsedMs: number | null;
}

export interface ResearchCitation {
  id: string;
  chunkId: string;
  documentId: string;
  titleSnapshot: string;
  pageStart: number;
  label: string;
}

export interface ResearchTask {
  id: string;
  question: string;
  status: ResearchStatus;
  statusLabel: string;
  stepLimit: number;
  failedStep: number | null;
  answer: string;
  citations: ResearchCitation[];
  steps: ResearchStep[];
  createdAt: string;
  finishedAt: string | null;
}

export type UnknownRecord = Record<string, unknown>;

export function isRecord(val: unknown): val is UnknownRecord {
  return typeof val === 'object' && val !== null && !Array.isArray(val);
}

function expectRecord(val: unknown, label: string): UnknownRecord {
  if (!isRecord(val)) {
    throw new Error(`响应格式无效：${label}`);
  }
  return val;
}

function reqString(obj: UnknownRecord, key: string): string {
  const v = obj[key];
  if (typeof v !== 'string') {
    throw new Error(`响应缺少字符串字段：${key}`);
  }
  return v;
}

export function optString(obj: UnknownRecord, key: string, fallback = ''): string {
  const v = obj[key];
  return typeof v === 'string' ? v : fallback;
}

function optNullableString(obj: UnknownRecord, key: string): string | null {
  const v = obj[key];
  return typeof v === 'string' ? v : null;
}

function optNumber(obj: UnknownRecord, key: string, fallback = 0): number {
  const v = obj[key];
  return typeof v === 'number' && Number.isFinite(v) ? v : fallback;
}

function optNullableNumber(obj: UnknownRecord, key: string): number | null {
  const v = obj[key];
  return typeof v === 'number' && Number.isFinite(v) ? v : null;
}

export function optBoolean(obj: UnknownRecord, key: string, fallback = false): boolean {
  const v = obj[key];
  return typeof v === 'boolean' ? v : fallback;
}

function optNullableBoolean(obj: UnknownRecord, key: string): boolean | null {
  const v = obj[key];
  return typeof v === 'boolean' ? v : null;
}

function optStringArray(obj: UnknownRecord, key: string): string[] {
  const v = obj[key];
  if (!Array.isArray(v)) {
    return [];
  }
  return v.filter((item): item is string => typeof item === 'string');
}

function optStringRecord(obj: UnknownRecord, key: string): Record<string, string> {
  const v = obj[key];
  if (!isRecord(v)) {
    return {};
  }
  const out: Record<string, string> = {};
  for (const [k, raw] of Object.entries(v)) {
    if (typeof raw === 'string') {
      out[k] = raw;
    }
  }
  return out;
}

function optNumberArray(obj: UnknownRecord, key: string): number[] {
  const v = obj[key];
  if (!Array.isArray(v)) {
    return [];
  }
  return v.filter((item): item is number => typeof item === 'number' && Number.isFinite(item));
}

export function isUserRole(val: unknown): val is UserRole {
  return val === '注册用户' || val === '系统管理员';
}

const DOC_STATUS_SET: ReadonlySet<string> = new Set(['待处理', '解析中', '向量化中', '已完成', '失败']);
function parseDocStatus(val: unknown): DocStatus {
  if (typeof val === 'string' && DOC_STATUS_SET.has(val)) {
    return val as DocStatus;
  }
  return '待处理';
}

const GRAPH_STATUS_SET: ReadonlySet<string> = new Set(['待抽取', '抽取中', '已完成', '失败']);
function parseGraphStatus(val: unknown): GraphStatus | null {
  if (typeof val === 'string' && GRAPH_STATUS_SET.has(val)) {
    return val as GraphStatus;
  }
  return null;
}

function parseAnswerKind(val: unknown): AnswerKind {
  if (val === 'kb' || val === 'faq' || val === 'web' || val === 'smalltalk' || val === 'refused') {
    return val;
  }
  return 'kb';
}

function parseModelKind(val: unknown): ModelKind {
  if (val === 'chat' || val === 'embedding' || val === 'rerank' || val === 'vision') {
    return val;
  }
  throw new Error('未知模型类型');
}

function parseModelProtocol(val: unknown): ModelProtocol {
  if (val === 'openai' || val === 'anthropic' || val === 'gemini' || val === 'ollama') {
    return val;
  }
  return 'openai';
}

function parseProbeStatus(val: unknown): ProbeStatus {
  if (val === 'ok' || val === 'unauthorized' || val === 'unreachable') {
    return val;
  }
  return 'unreachable';
}

export function parseLoginResult(raw: unknown): LoginResult {
  const obj = expectRecord(raw, 'LoginResult');
  const roleVal = obj.role;
  if (!isUserRole(roleVal)) {
    throw new Error('登录响应包含无效角色');
  }
  return {
    accessToken: reqString(obj, 'access_token'),
    tokenType: optString(obj, 'token_type', 'Bearer'),
    expiresIn: optNumber(obj, 'expires_in', 7200),
    role: roleVal,
    emailVerified: optBoolean(obj, 'email_verified', false),
  };
}

export function parsePublicUser(raw: unknown): PublicUser {
  const obj = expectRecord(raw, 'PublicUser');
  const roleVal = obj.role;
  if (!isUserRole(roleVal)) {
    throw new Error('用户信息包含无效角色');
  }
  return {
    id: reqString(obj, 'id'),
    email: reqString(obj, 'email'),
    name: reqString(obj, 'name'),
    role: roleVal,
    emailVerified: optBoolean(obj, 'email_verified', false),
    storageBytes: optNumber(obj, 'storage_bytes', 0),
  };
}

export function parseRegisterResult(raw: unknown): RegisterResult {
  const obj = expectRecord(raw, 'RegisterResult');
  const base = parsePublicUser(obj);
  const message = optString(obj, 'message', '');
  return {
    ...base,
    ...(typeof obj.email_dispatched === 'boolean' ? { emailDispatched: obj.email_dispatched } : {}),
    ...(message ? { message } : {}),
  };
}

export function parseEmailDispatchResult(raw: unknown): EmailDispatchResult {
  const obj = expectRecord(raw, 'EmailDispatchResult');
  return {
    alreadyVerified: optBoolean(obj, 'already_verified', false),
    emailDispatched: optBoolean(obj, 'email_dispatched', false),
    message: optString(obj, 'message', ''),
  };
}

export function parseMessageResult(raw: unknown): MessageResult {
  const obj = expectRecord(raw, 'MessageResult');
  return {
    message: optString(obj, 'message', ''),
  };
}

export function parseHealthStatus(raw: unknown): HealthStatus {
  const obj = expectRecord(raw, 'HealthStatus');
  return {
    status: optString(obj, 'status', 'unknown'),
    docreader: optString(obj, 'docreader', 'unknown'),
  };
}

export function parseTag(raw: unknown): Tag {
  const obj = expectRecord(raw, 'Tag');
  return {
    id: reqString(obj, 'id'),
    name: reqString(obj, 'name'),
  };
}

export function parseTagList(raw: unknown): Tag[] {
  if (!Array.isArray(raw)) {
    throw new Error('标签列表格式无效');
  }
  return raw.map(parseTag);
}

export function parseKB(raw: unknown): KB {
  const obj = expectRecord(raw, 'KB');
  return {
    id: reqString(obj, 'id'),
    name: reqString(obj, 'name'),
    graphEnabled: optBoolean(obj, 'graph_enabled', true),
    answerInstruction: optNullableString(obj, 'answer_instruction'),
    retrievalThreshold: optNullableNumber(obj, 'retrieval_threshold'),
    documentCount: optNumber(obj, 'document_count', 0),
    readyCount: optNumber(obj, 'ready_count', 0),
  };
}

export function parseKBList(raw: unknown): KB[] {
  const obj = expectRecord(raw, 'KBList');
  const items = Array.isArray(obj.items) ? obj.items : [];
  return items.map(parseKB);
}

export function parseDoc(raw: unknown): Doc {
  const obj = expectRecord(raw, 'Doc');
  const rawTags = Array.isArray(obj.tags) ? obj.tags : [];
  return {
    id: reqString(obj, 'id'),
    kbId: reqString(obj, 'kb_id'),
    sourceType: optString(obj, 'source_type', 'pdf'),
    title: reqString(obj, 'title'),
    status: parseDocStatus(obj.status),
    graphStatus: parseGraphStatus(obj.graph_status),
    year: optNullableNumber(obj, 'year'),
    authors: optStringArray(obj, 'authors'),
    tags: rawTags.map(parseTag),
    failureReason: optNullableString(obj, 'failure_reason'),
    skippedPages: optNumberArray(obj, 'skipped_pages'),
    relativePath: optNullableString(obj, 'relative_path'),
    sourceUrl: optNullableString(obj, 'source_url'),
    venue: optNullableString(obj, 'venue'),
    volume: optNullableString(obj, 'volume'),
    issue: optNullableString(obj, 'issue'),
    pages: optNullableString(obj, 'pages'),
    doi: optNullableString(obj, 'doi'),
    extraMeta: optStringRecord(obj, 'extra_meta'),
    pageCount: optNullableNumber(obj, 'page_count'),
    hasPhysicalPages: optNullableBoolean(obj, 'has_physical_pages'),
    manualRetryCount: optNullableNumber(obj, 'manual_retry_count'),
    sizeBytes: optNullableNumber(obj, 'size_bytes'),
    createdAt: optString(obj, 'created_at', ''),
  };
}

export function parseDocPage(raw: unknown): PageResult<Doc> {
  const obj = expectRecord(raw, 'DocPage');
  const items = Array.isArray(obj.items) ? obj.items.map(parseDoc) : [];
  return {
    items,
    page: optNumber(obj, 'page', 1),
    pageSize: optNumber(obj, 'page_size', 20),
    total: optNumber(obj, 'total', items.length),
  };
}

export function parseChunkDetail(raw: unknown): ChunkDetail {
  const obj = expectRecord(raw, 'ChunkDetail');
  return {
    text: reqString(obj, 'text'),
    pageStart: optNumber(obj, 'page_start', 1),
    parentText: optString(obj, 'parent_text', ''),
  };
}

function reqArray(obj: UnknownRecord, key: string): unknown[] {
  const v = obj[key];
  if (!Array.isArray(v)) {
    throw new Error(`响应缺少数组字段：${key}`);
  }
  return v;
}

function parseGraphNode(raw: unknown): GraphNode {
  const obj = expectRecord(raw, 'GraphNode');
  return {
    id: reqString(obj, 'id'),
    name: reqString(obj, 'name'),
    type: reqString(obj, 'type'),
    documentId: optNullableString(obj, 'document_id'),
  };
}

function parseGraphEdge(raw: unknown): GraphEdge {
  const obj = expectRecord(raw, 'GraphEdge');
  return {
    id: reqString(obj, 'id'),
    type: reqString(obj, 'type'),
    source: reqString(obj, 'source'),
    target: reqString(obj, 'target'),
    suspended: optBoolean(obj, 'suspended', false),
  };
}

export function parseGraphView(raw: unknown): GraphView {
  const obj = expectRecord(raw, 'GraphView');
  return {
    nodes: reqArray(obj, 'nodes').map(parseGraphNode),
    edges: reqArray(obj, 'edges').map(parseGraphEdge),
    truncated: optBoolean(obj, 'truncated', false),
  };
}

function parseGraphSourcePage(raw: unknown): GraphSourcePage {
  const obj = expectRecord(raw, 'GraphSourcePage');
  return {
    documentId: reqString(obj, 'document_id'),
    title: reqString(obj, 'title'),
    pageStart: optNumber(obj, 'page_start', 0),
  };
}

export function parseGraphNodeDetail(raw: unknown): GraphNodeDetail {
  const obj = expectRecord(raw, 'GraphNodeDetail');
  return {
    id: reqString(obj, 'id'),
    name: reqString(obj, 'name'),
    type: reqString(obj, 'type'),
    documentId: optNullableString(obj, 'document_id'),
    sources: reqArray(obj, 'sources').map(parseGraphSourcePage),
  };
}

function parseGraphEvidence(raw: unknown): GraphEvidence {
  const obj = expectRecord(raw, 'GraphEvidence');
  return {
    documentId: reqString(obj, 'document_id'),
    chunkId: reqString(obj, 'chunk_id'),
    pageStart: optNumber(obj, 'page_start', 0),
    sentence: reqString(obj, 'sentence'),
  };
}

export function parseGraphEdgeDetail(raw: unknown): GraphEdgeDetail {
  const obj = expectRecord(raw, 'GraphEdgeDetail');
  return {
    id: reqString(obj, 'id'),
    type: reqString(obj, 'type'),
    source: reqString(obj, 'source'),
    target: reqString(obj, 'target'),
    evidence: reqArray(obj, 'evidence').map(parseGraphEvidence),
  };
}

function parseGraphStage(raw: unknown): GraphStage {
  const obj = expectRecord(raw, 'GraphStage');
  return {
    name: reqString(obj, 'name'),
    status: reqString(obj, 'status'),
  };
}

export function parseGraphExtraction(raw: unknown): GraphExtraction {
  const obj = expectRecord(raw, 'GraphExtraction');
  return {
    graphStatus: parseGraphStatus(obj.graph_status),
    failureReason: optNullableString(obj, 'failure_reason'),
    manualRetryCount: optNumber(obj, 'manual_retry_count', 0),
    stages: reqArray(obj, 'stages').map(parseGraphStage),
  };
}

export interface SuggestedQuestions {
  questions: string[];
  action: string;
  status: string | null;
}

export function parseSuggestedQuestions(raw: unknown): SuggestedQuestions {
  const obj = expectRecord(raw, 'SuggestedQuestions');
  const questions = reqArray(obj, 'questions').map((item) => {
    if (typeof item !== 'string' || item.trim() === '') {
      throw new Error('推荐问题格式无效');
    }
    return item;
  });
  return {
    questions,
    action: optString(obj, 'action', 'fill'),
    status: optNullableString(obj, 'status'),
  };
}

export function parseUnresolvedReferences(raw: unknown): UnresolvedReferences {
  if (!Array.isArray(raw)) {
    throw new Error('未匹配引用格式无效');
  }
  return raw.map((item) => {
    if (typeof item !== 'string') {
      throw new Error('未匹配引用格式无效');
    }
    return item;
  });
}

export function parseExternalSource(raw: unknown): ExternalSource {
  const obj = expectRecord(raw, 'ExternalSource');
  const alias = optString(obj, 'alias', '');
  return {
    ...(alias ? { alias } : {}),
    title: optString(obj, 'title', ''),
    url: optString(obj, 'url', ''),
  };
}

export function parseCitation(raw: unknown): Citation {
  const obj = expectRecord(raw, 'Citation');
  return {
    chunkId: optNullableString(obj, 'chunk_id'),
    documentId: optNullableString(obj, 'document_id'),
    label: optString(obj, 'label', ''),
    origin: optString(obj, 'origin', 'kb'),
    graphSupplement: optBoolean(obj, 'graph_supplement', false),
  };
}

export function parseQAFeedback(raw: unknown): QAFeedback {
  const obj = expectRecord(raw, 'QAFeedback');
  const rawRating = optString(obj, 'rating', '');
  const rating: FeedbackRating = rawRating === 'down' ? 'down' : 'up';
  const rawReason = optString(obj, 'reason', '');
  let reason: FeedbackReason | '' = '';
  if (
    rawReason === 'wrong_citation' ||
    rawReason === 'off_topic' ||
    rawReason === 'incomplete' ||
    rawReason === 'wrong_relation' ||
    rawReason === 'other'
  ) {
    reason = rawReason;
  }
  return {
    turnId: reqString(obj, 'turn_id'),
    rating,
    reason,
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

function parseQATurn(raw: unknown): QATurn {
  const obj = expectRecord(raw, 'QATurn');
  const rawCites = Array.isArray(obj.citations) ? obj.citations : [];
  const rawExternal = Array.isArray(obj.external_sources) ? obj.external_sources : [];
  return {
    id: reqString(obj, 'id'),
    question: optString(obj, 'question', ''),
    answer: optString(obj, 'answer', ''),
    answerKind: parseAnswerKind(obj.answer_kind),
    rewritten: optBoolean(obj, 'rewritten', false),
    reranked: optBoolean(obj, 'reranked', false),
    webSearch: optBoolean(obj, 'web_search', false),
    createdAt: optString(obj, 'created_at', ''),
    citations: rawCites.map(parseCitation),
    externalSources: rawExternal.map(parseExternalSource),
    feedback: obj.feedback != null ? parseQAFeedback(obj.feedback) : null,
  };
}

export function parseQASession(raw: unknown): QASession {
  const obj = expectRecord(raw, 'QASession');
  const rawTurns = Array.isArray(obj.turns) ? obj.turns : [];
  return {
    id: reqString(obj, 'id'),
    title: optString(obj, 'title', '新会话'),
    createdAt: optString(obj, 'created_at', ''),
    updatedAt: optString(obj, 'updated_at', ''),
    turns: rawTurns.map(parseQATurn),
  };
}

export function parseQASessionPage(raw: unknown): PageResult<QASession> {
  const obj = expectRecord(raw, 'QASessionPage');
  const items = Array.isArray(obj.items) ? obj.items.map(parseQASession) : [];
  return {
    items,
    page: optNumber(obj, 'page', 1),
    pageSize: optNumber(obj, 'page_size', 20),
    total: optNumber(obj, 'total', items.length),
  };
}

export function parseRetrievalItem(raw: unknown): RetrievalItem {
  const obj = expectRecord(raw, 'RetrievalItem');
  const origin = optString(obj, 'origin', '');
  const url = optString(obj, 'url', '');
  return {
    alias: optString(obj, 'alias', ''),
    ...(origin ? { origin } : {}),
    chunkId: optString(obj, 'chunk_id', ''),
    documentId: optString(obj, 'document_id', ''),
    title: optString(obj, 'title', ''),
    page: optNumber(obj, 'page', 1),
    ...(url ? { url } : {}),
    label: optString(obj, 'label', ''),
    graphSupplement: optBoolean(obj, 'graph_supplement', false),
  };
}

export function parseModelConfig(raw: unknown): ModelConfig {
  const obj = expectRecord(raw, 'ModelConfig');
  const apiKey = optString(obj, 'api_key', '');
  const modelName = optString(obj, 'model_name', '');
  return {
    id: optString(obj, 'id', ''),
    kind: parseModelKind(obj.kind),
    name: optString(obj, 'name', '') || modelName,
    protocol: parseModelProtocol(obj.protocol),
    baseUrl: optString(obj, 'base_url', ''),
    modelName,
    apiKey,
    hasApiKey: optBoolean(obj, 'has_api_key', Boolean(apiKey)),
    dimension: optNullableNumber(obj, 'dimension'),
    isActive: optBoolean(obj, 'is_active', true),
    updatedAt: optNullableString(obj, 'updated_at') ?? undefined,
  };
}

export function parseModelConfigList(raw: unknown): ModelConfig[] {
  const obj = expectRecord(raw, 'ModelConfigList');
  const items = Array.isArray(obj.items) ? obj.items : [];
  return items.map(parseModelConfig);
}

export function parseChatModelOption(raw: unknown): ChatModelOption {
  const obj = expectRecord(raw, 'ChatModelOption');
  const modelName = optString(obj, 'model_name', '');
  return {
    id: optString(obj, 'id', ''),
    name: optString(obj, 'name', '') || modelName,
    protocol: parseModelProtocol(obj.protocol),
    modelName,
    isActive: optBoolean(obj, 'is_active', false),
  };
}

export function parseChatModelOptionList(raw: unknown): ChatModelOption[] {
  const obj = expectRecord(raw, 'ChatModelOptionList');
  const items = Array.isArray(obj.items) ? obj.items : [];
  return items.map(parseChatModelOption);
}

export function parseProbeResult(raw: unknown): ProbeResult {
  const obj = expectRecord(raw, 'ProbeResult');
  return {
    result: parseProbeStatus(obj.result),
    message: optString(obj, 'message', ''),
    elapsedMs: optNumber(obj, 'elapsed_ms', 0),
  };
}

export function parseReadingPage(raw: unknown): ReadingPage {
  const obj = expectRecord(raw, 'ReadingPage');
  return {
    title: optString(obj, 'title', ''),
    sourceType: optString(obj, 'source_type', ''),
    page: optNumber(obj, 'page', 1),
    pageCount: Math.max(1, optNumber(obj, 'page_count', 1)),
    hasOriginalFile: optBoolean(obj, 'has_original_file', false),
    sourceText: optString(obj, 'source_text', ''),
    translation: optNullableString(obj, 'translation'),
    cached: optBoolean(obj, 'cached', false),
  };
}

export function parseChunkItem(raw: unknown): ChunkItem {
  const obj = expectRecord(raw, 'ChunkItem');
  return {
    id: reqString(obj, 'id'),
    text: optString(obj, 'text', ''),
    pageStart: Math.max(1, optNumber(obj, 'page_start', 1)),
    kind: optString(obj, 'kind', 'text'),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    paragraphIndex: Math.max(1, optNumber(obj, 'paragraph_index', 1)),
  };
}

export function parseChunkPage(raw: unknown): PageResult<ChunkItem> {
  const obj = expectRecord(raw, 'ChunkPage');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  const items = rawItems.map(parseChunkItem);
  return {
    items,
    page: Math.max(1, optNumber(obj, 'page', 1)),
    pageSize: Math.max(1, optNumber(obj, 'page_size', 20)),
    total: Math.max(0, optNumber(obj, 'total', items.length)),
  };
}

export function parseChunkRevision(raw: unknown): ChunkRevision {
  const obj = expectRecord(raw, 'ChunkRevision');
  return {
    id: reqString(obj, 'id'),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    text: optString(obj, 'text', ''),
    createdAt: optString(obj, 'created_at', ''),
  };
}

export function parseChunkRevisionList(raw: unknown): ChunkRevision[] {
  const obj = expectRecord(raw, 'ChunkRevisionList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseChunkRevision);
}

export function parseNoteCitation(raw: unknown): NoteCitation {
  const obj = expectRecord(raw, 'NoteCitation');
  return {
    chunkId: reqString(obj, 'chunk_id'),
    pageStart: Math.max(1, optNumber(obj, 'page_start', 1)),
  };
}

export function parseNoteSection(raw: unknown): NoteSection {
  const obj = expectRecord(raw, 'NoteSection');
  const rawCites = Array.isArray(obj.citations) ? obj.citations : [];
  return {
    key: reqString(obj, 'key'),
    title: optString(obj, 'title', ''),
    content: optString(obj, 'content', ''),
    citations: rawCites.map(parseNoteCitation),
  };
}

export function parseNoteDraft(raw: unknown): NoteDraft {
  const obj = expectRecord(raw, 'NoteDraft');
  const rawSections = Array.isArray(obj.sections) ? obj.sections : [];
  return {
    documentId: optString(obj, 'document_id', ''),
    title: optString(obj, 'title', ''),
    sections: rawSections.map(parseNoteSection),
    segmented: Boolean(obj.segmented),
  };
}

export function parseDocumentNote(raw: unknown): DocumentNote {
  const obj = expectRecord(raw, 'DocumentNote');
  const rawSections = Array.isArray(obj.sections) ? obj.sections : [];
  return {
    id: reqString(obj, 'id'),
    documentId: optString(obj, 'document_id', ''),
    currentVersionId: optString(obj, 'current_version_id', ''),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    sections: rawSections.map(parseNoteSection),
    createdAt: optString(obj, 'created_at', ''),
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

export function parseDocumentNoteResponse(raw: unknown): DocumentNote | null {
  const obj = expectRecord(raw, 'DocumentNoteResponse');
  if (obj.note === null || obj.note === undefined) {
    return null;
  }
  return parseDocumentNote(obj.note);
}

export function parseNoteVersion(raw: unknown): NoteVersion {
  const obj = expectRecord(raw, 'NoteVersion');
  const rawSections = Array.isArray(obj.sections) ? obj.sections : [];
  return {
    id: reqString(obj, 'id'),
    noteId: optString(obj, 'note_id', ''),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    sections: rawSections.map(parseNoteSection),
    createdAt: optString(obj, 'created_at', ''),
  };
}

export function parseNoteVersionList(raw: unknown): NoteVersion[] {
  const obj = expectRecord(raw, 'NoteVersionList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseNoteVersion);
}

export function parseFAQItem(raw: unknown): FAQItem {
  const obj = expectRecord(raw, 'FAQItem');
  return {
    id: reqString(obj, 'id'),
    kbId: optString(obj, 'kb_id', ''),
    question: optString(obj, 'question', ''),
    answer: optString(obj, 'answer', ''),
    similar: optStringArray(obj, 'similar'),
    negative: optStringArray(obj, 'negative'),
    createdAt: optString(obj, 'created_at', ''),
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

export function parseFAQList(raw: unknown): FAQItem[] {
  const obj = expectRecord(raw, 'FAQList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseFAQItem);
}

export function parseCitationExportResult(raw: unknown): CitationExportResult {
  const obj = expectRecord(raw, 'CitationExportResult');
  const rawMissing = Array.isArray(obj.missing) ? obj.missing : [];
  const missing: CitationMissing[] = rawMissing.map((item) => {
    const rec = expectRecord(item, 'CitationMissing');
    return {
      documentId: optString(rec, 'document_id', ''),
      title: optString(rec, 'title', ''),
      fields: optStringArray(rec, 'fields'),
    };
  });
  return {
    missing,
    fileName: optString(obj, 'file_name', 'citations.bib'),
    content: optString(obj, 'content', ''),
  };
}

export function serializeScope(scope: QAScope): UnknownRecord {
  switch (scope.type) {
    case 'all':
      return { type: 'all' };
    case 'kb':
      return { type: 'kb', kb_id: scope.kbId };
    case 'tags':
      return { type: 'tags', tag_ids: scope.tagIds };
    case 'documents':
      return { type: 'documents', document_ids: scope.documentIds };
  }
}

function parseAdminLogType(val: unknown): AdminLogType {
  if (val === 'request' || val === 'ingest' || val === 'graph' || val === 'research' || val === 'model') {
    return val;
  }
  return 'request';
}

export function parseAdminLogItem(raw: unknown): AdminLogItem {
  const obj = expectRecord(raw, 'AdminLogItem');
  return {
    id: reqString(obj, 'id'),
    type: parseAdminLogType(obj.type),
    requestId: optString(obj, 'request_id', ''),
    userId: optString(obj, 'user_id', ''),
    method: optString(obj, 'method', ''),
    path: optString(obj, 'path', ''),
    kind: optString(obj, 'kind', ''),
    targetId: optString(obj, 'target_id', ''),
    model: optString(obj, 'model', ''),
    status: optString(obj, 'status', ''),
    statusCode: optNullableNumber(obj, 'status_code'),
    elapsedMs: optNullableNumber(obj, 'elapsed_ms'),
    attempt: optNullableNumber(obj, 'attempt'),
    promptTokens: optNullableNumber(obj, 'prompt_tokens'),
    completionTokens: optNullableNumber(obj, 'completion_tokens'),
    promptHash: optString(obj, 'prompt_hash', ''),
    summary: optString(obj, 'summary', ''),
    createdAt: optString(obj, 'created_at', ''),
  };
}

export function parseAdminLogPage(raw: unknown): AdminLogPage {
  const obj = expectRecord(raw, 'AdminLogPage');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return {
    items: rawItems.map(parseAdminLogItem),
    total: Math.max(0, optNumber(obj, 'total', 0)),
    page: Math.max(1, optNumber(obj, 'page', 1)),
    pageSize: Math.max(1, optNumber(obj, 'page_size', 50)),
  };
}

export function parseIngestProgress(raw: unknown): IngestProgress {
  const obj = expectRecord(raw, 'IngestProgress');
  const rawStages = Array.isArray(obj.stages) ? obj.stages : [];
  const stages: IngestStage[] = rawStages.map((item) => {
    const rec = expectRecord(item, 'IngestStage');
    return {
      name: optString(rec, 'name', ''),
      status: optString(rec, 'status', 'pending'),
      startedAt: optNullableString(rec, 'started_at'),
      finishedAt: optNullableString(rec, 'finished_at'),
    };
  });
  return {
    documentId: reqString(obj, 'document_id'),
    documentStatus: optString(obj, 'document_status', ''),
    attempt: Math.max(0, optNumber(obj, 'attempt', 0)),
    manualRetryCount: Math.max(0, optNumber(obj, 'manual_retry_count', 0)),
    heartbeatAt: optNullableString(obj, 'heartbeat_at'),
    stages,
  };
}

function parseWikiSourceRef(raw: unknown): WikiSourceRef {
  const rec = expectRecord(raw, 'WikiSourceRef');
  return {
    chunkId: reqString(rec, 'chunk_id'),
    documentId: optString(rec, 'document_id', ''),
    pageStart: Math.max(1, optNumber(rec, 'page_start', 1)),
    titleSnapshot: optString(rec, 'title_snapshot', ''),
  };
}

function parseWikiLinkRef(raw: unknown): WikiLinkRef {
  const rec = expectRecord(raw, 'WikiLinkRef');
  return {
    id: reqString(rec, 'id'),
    slug: optString(rec, 'slug', ''),
    title: optString(rec, 'title', ''),
  };
}

export function parseWikiGeneration(raw: unknown): WikiGeneration {
  const obj = expectRecord(raw, 'WikiGeneration');
  const rawStatus = optString(obj, 'status', 'running');
  const status: WikiGenerationStatus =
    rawStatus === 'succeeded' || rawStatus === 'failed' ? rawStatus : 'running';
  return {
    id: reqString(obj, 'id'),
    kbId: optString(obj, 'kb_id', ''),
    status,
    totalPages: Math.max(0, optNumber(obj, 'total_pages', 0)),
    completedPages: Math.max(0, optNumber(obj, 'completed_pages', 0)),
    errorMessage: optNullableString(obj, 'error_message'),
    createdAt: optString(obj, 'created_at', ''),
    finishedAt: optNullableString(obj, 'finished_at'),
  };
}

export function parseWikiPageSummary(raw: unknown): WikiPageSummary {
  const obj = expectRecord(raw, 'WikiPageSummary');
  return {
    id: reqString(obj, 'id'),
    kbId: optString(obj, 'kb_id', ''),
    slug: optString(obj, 'slug', ''),
    title: optString(obj, 'title', ''),
    currentVersionId: optString(obj, 'current_version_id', ''),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    sourceCount: Math.max(0, optNumber(obj, 'source_count', 0)),
    linkCount: Math.max(0, optNumber(obj, 'link_count', 0)),
    backlinkCount: Math.max(0, optNumber(obj, 'backlink_count', 0)),
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

export function parseWikiPageSummaryList(raw: unknown): WikiPageSummary[] {
  const obj = expectRecord(raw, 'WikiPageSummaryList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseWikiPageSummary);
}

export function parseWikiPageDetail(raw: unknown): WikiPageDetail {
  const obj = expectRecord(raw, 'WikiPageDetail');
  const rawSources = Array.isArray(obj.sources) ? obj.sources : [];
  const rawOutgoing = Array.isArray(obj.outgoing_links) ? obj.outgoing_links : [];
  const rawBacklinks = Array.isArray(obj.backlinks) ? obj.backlinks : [];
  return {
    id: reqString(obj, 'id'),
    kbId: optString(obj, 'kb_id', ''),
    slug: optString(obj, 'slug', ''),
    title: optString(obj, 'title', ''),
    currentVersionId: optString(obj, 'current_version_id', ''),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    body: optString(obj, 'body', ''),
    sources: rawSources.map(parseWikiSourceRef),
    outgoingLinks: rawOutgoing.map(parseWikiLinkRef),
    backlinks: rawBacklinks.map(parseWikiLinkRef),
    createdAt: optString(obj, 'created_at', ''),
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

export function parseWikiPageVersion(raw: unknown): WikiPageVersion {
  const obj = expectRecord(raw, 'WikiPageVersion');
  const rawSources = Array.isArray(obj.sources) ? obj.sources : [];
  return {
    id: reqString(obj, 'id'),
    pageId: optString(obj, 'page_id', ''),
    versionNo: Math.max(1, optNumber(obj, 'version_no', 1)),
    body: optString(obj, 'body', ''),
    sources: rawSources.map(parseWikiSourceRef),
    origin: optString(obj, 'origin', 'generated'),
    createdAt: optString(obj, 'created_at', ''),
  };
}

export function parseWikiPageVersionList(raw: unknown): WikiPageVersion[] {
  const obj = expectRecord(raw, 'WikiPageVersionList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseWikiPageVersion);
}

function parseResearchStepRef(raw: unknown): ResearchStepRef {
  const rec = expectRecord(raw, 'ResearchStepRef');
  return {
    alias: optString(rec, 'alias', ''),
    chunkId: optString(rec, 'chunk_id', ''),
    documentId: optString(rec, 'document_id', ''),
    pageId: optString(rec, 'page_id', ''),
    title: optString(rec, 'title', ''),
    pageStart: optNumber(rec, 'page_start', 0),
    kind: optString(rec, 'kind', 'chunk'),
  };
}

export function parseResearchStep(raw: unknown): ResearchStep {
  const obj = expectRecord(raw, 'ResearchStep');
  const rawRefs = Array.isArray(obj.result_refs) ? obj.result_refs : [];
  const params = isRecord(obj.params_summary) ? obj.params_summary : {};
  return {
    id: reqString(obj, 'id'),
    taskId: optString(obj, 'task_id', ''),
    position: Math.max(1, optNumber(obj, 'position', 1)),
    action: optString(obj, 'action', ''),
    actionLabel: optString(obj, 'action_label', ''),
    paramsSummary: params,
    resultRefs: rawRefs.map(parseResearchStepRef),
    status: optString(obj, 'status', 'running'),
    startedAt: optString(obj, 'started_at', ''),
    elapsedMs: optNullableNumber(obj, 'elapsed_ms'),
  };
}

export function parseResearchCitation(raw: unknown): ResearchCitation {
  const rec = expectRecord(raw, 'ResearchCitation');
  return {
    id: optString(rec, 'id', ''),
    chunkId: optString(rec, 'chunk_id', ''),
    documentId: optString(rec, 'document_id', ''),
    titleSnapshot: optString(rec, 'title_snapshot', ''),
    pageStart: Math.max(1, optNumber(rec, 'page_start', 1)),
    label: optString(rec, 'label', ''),
  };
}

function parseResearchStatus(val: unknown): ResearchStatus {
  if (val === 'running' || val === 'stopped' || val === 'failed' || val === 'completed') {
    return val;
  }
  return 'running';
}

export function parseResearchTask(raw: unknown): ResearchTask {
  const obj = expectRecord(raw, 'ResearchTask');
  const rawSteps = Array.isArray(obj.steps) ? obj.steps : [];
  const rawCits = Array.isArray(obj.citations) ? obj.citations : [];
  return {
    id: reqString(obj, 'id'),
    question: optString(obj, 'question', ''),
    status: parseResearchStatus(obj.status),
    statusLabel: optString(obj, 'status_label', ''),
    stepLimit: Math.max(1, optNumber(obj, 'step_limit', 8)),
    failedStep: optNullableNumber(obj, 'failed_step'),
    answer: optString(obj, 'answer', ''),
    citations: rawCits.map(parseResearchCitation),
    steps: rawSteps.map(parseResearchStep),
    createdAt: optString(obj, 'created_at', ''),
    finishedAt: optNullableString(obj, 'finished_at'),
  };
}

export function parseResearchTaskList(raw: unknown): ResearchTask[] {
  const obj = expectRecord(raw, 'ResearchTaskList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseResearchTask);
}

export interface APIKeyRecord {
  id: string;
  name: string;
  prefix: string;
  status: 'active' | 'revoked';
  createdAt: string;
  lastUsedAt: string | null;
  revokedAt: string | null;
}

export interface CreatedAPIKey extends APIKeyRecord {
  apiKey: string;
}

export function parseAPIKeyRecord(raw: unknown): APIKeyRecord {
  const obj = expectRecord(raw, 'APIKeyRecord');
  const rawStatus = optString(obj, 'status', 'active');
  return {
    id: reqString(obj, 'id'),
    name: optString(obj, 'name', ''),
    prefix: optString(obj, 'prefix', ''),
    status: rawStatus === 'revoked' ? 'revoked' : 'active',
    createdAt: optString(obj, 'created_at', ''),
    lastUsedAt: optNullableString(obj, 'last_used_at'),
    revokedAt: optNullableString(obj, 'revoked_at'),
  };
}

export function parseAPIKeyList(raw: unknown): APIKeyRecord[] {
  const obj = expectRecord(raw, 'APIKeyList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseAPIKeyRecord);
}

export function parseCreatedAPIKey(raw: unknown): CreatedAPIKey {
  const obj = expectRecord(raw, 'CreatedAPIKey');
  return {
    ...parseAPIKeyRecord(obj),
    apiKey: reqString(obj, 'api_key'),
  };
}

export interface SyncSource {
  id: string;
  kbId: string;
  kind: 'webpage' | 'rss';
  url: string;
  title: string;
  status: 'idle' | 'ok' | 'failed';
  lastError: string | null;
  lastSyncedAt: string | null;
  lastSyncedDay: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface SyncRunResult {
  source: SyncSource;
  createdCount: number;
  skippedCount: number;
  documentIds: string[];
  skipped: boolean;
  message: string;
}

export function parseSyncSource(raw: unknown): SyncSource {
  const obj = expectRecord(raw, 'SyncSource');
  const rawKind = optString(obj, 'kind', 'webpage');
  const rawStatus = optString(obj, 'status', 'idle');
  return {
    id: reqString(obj, 'id'),
    kbId: optString(obj, 'kb_id', ''),
    kind: rawKind === 'rss' ? 'rss' : 'webpage',
    url: optString(obj, 'url', ''),
    title: optString(obj, 'title', ''),
    status: rawStatus === 'ok' || rawStatus === 'failed' ? rawStatus : 'idle',
    lastError: optNullableString(obj, 'last_error'),
    lastSyncedAt: optNullableString(obj, 'last_synced_at'),
    lastSyncedDay: optNullableString(obj, 'last_synced_day'),
    createdAt: optString(obj, 'created_at', ''),
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

export function parseSyncSourceList(raw: unknown): SyncSource[] {
  const obj = expectRecord(raw, 'SyncSourceList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseSyncSource);
}

export function parseSyncRunResult(raw: unknown): SyncRunResult {
  const obj = expectRecord(raw, 'SyncRunResult');
  const docIds = Array.isArray(obj.document_ids)
    ? obj.document_ids.filter((item): item is string => typeof item === 'string')
    : [];
  return {
    source: parseSyncSource(obj.source),
    createdCount: optNumber(obj, 'created_count', 0),
    skippedCount: optNumber(obj, 'skipped_count', 0),
    documentIds: docIds,
    skipped: optBoolean(obj, 'skipped', false),
    message: optString(obj, 'message', ''),
  };
}

export interface UserPreference {
  id: string;
  kind: 'address' | 'language';
  value: string;
  status: 'pending' | 'confirmed';
  sourceText: string | null;
  createdAt: string;
  confirmedAt: string | null;
  updatedAt: string;
}

export function parseUserPreference(raw: unknown): UserPreference {
  const obj = expectRecord(raw, 'UserPreference');
  const rawKind = optString(obj, 'kind', 'language');
  const rawStatus = optString(obj, 'status', 'pending');
  return {
    id: reqString(obj, 'id'),
    kind: rawKind === 'address' ? 'address' : 'language',
    value: optString(obj, 'value', ''),
    status: rawStatus === 'confirmed' ? 'confirmed' : 'pending',
    sourceText: optNullableString(obj, 'source_text'),
    createdAt: optString(obj, 'created_at', ''),
    confirmedAt: optNullableString(obj, 'confirmed_at'),
    updatedAt: optString(obj, 'updated_at', ''),
  };
}

export function parseUserPreferenceList(raw: unknown): UserPreference[] {
  const obj = expectRecord(raw, 'UserPreferenceList');
  const rawItems = Array.isArray(obj.items) ? obj.items : [];
  return rawItems.map(parseUserPreference);
}
