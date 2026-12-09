<script setup lang="ts">
import type { FeedbackReason, QATurn, RetrievalItem } from '../../api/types';
import CitationList from '../CitationList.vue';
import { FEEDBACK_REASON_OPTIONS, formatFeedbackBadge } from '../../lib/feedback';
import { formatBeijingTime } from '../../lib/time';

const props = defineProps<{
  turn: QATurn;
  retrievalItems?: RetrievalItem[];
  showRetrieval: boolean;
  savingFeedback: boolean;
  downEditing: boolean;
  feedbackError: string;
}>();

const emit = defineEmits<{
  'update:showRetrieval': [value: boolean];
  upvote: [turnId: string];
  toggleDown: [turnId: string];
  downvote: [turnId: string, reason: FeedbackReason | ''];
  cancelDown: [];
}>();
</script>

<template>
  <article class="qa-turn-card">
    <div class="chat-msg-user">
      <div class="chat-bubble-user">{{ props.turn.question }}</div>
    </div>

    <div class="chat-msg-assistant">
      <div class="chat-avatar" aria-hidden="true">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none">
          <path
            d="M12 3l2.2 5.4L20 10.6l-5.8 2.2L12 18.2l-2.2-5.4L4 10.6l5.8-2.2L12 3Z"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linejoin="round"
          />
        </svg>
      </div>

      <div class="chat-assistant-body">
        <div v-if="props.retrievalItems?.length" class="retrieval-box">
          <button
            type="button"
            class="btn btn-ghost btn-sm"
            style="margin-bottom: 6px; padding-left: 4px"
            @click="emit('update:showRetrieval', !props.showRetrieval)"
          >
            本次检索（{{ props.retrievalItems.length }} 条候选）{{ props.showRetrieval ? '▾' : '▸' }}
          </button>
          <ul v-if="props.showRetrieval" style="margin: 0; padding-left: 18px">
            <li
              v-for="item in props.retrievalItems"
              :key="item.alias + (item.chunkId || item.url || '')"
            >
              <span>[{{ item.alias }}] {{ item.label }}</span>
              <span v-if="item.origin === 'web'" class="badge badge-info" style="margin-left: 6px">
                公开网页
              </span>
              <span v-if="item.graphSupplement" class="badge badge-warn" style="margin-left: 6px">
                图谱补充
              </span>
            </li>
          </ul>
        </div>

        <div class="qa-answer">{{ props.turn.answer }}</div>

        <CitationList :citations="props.turn.citations" :external-sources="props.turn.externalSources" />

        <div class="meta-row" style="margin-top: 10px">
          <span>{{ formatBeijingTime(props.turn.createdAt) }}</span>
          <span v-if="props.turn.answerKind === 'refused'" class="badge badge-warn">未找到依据</span>
          <template v-else-if="props.turn.answerKind === 'faq'">
            <span>·</span>
            <span>来自 FAQ</span>
          </template>
          <template v-else-if="props.turn.answerKind === 'web'">
            <span>·</span>
            <span>公开网页补充</span>
          </template>
          <template v-else-if="props.turn.answerKind === 'smalltalk'">
            <span>·</span>
            <span>寒暄</span>
          </template>
          <template v-if="props.turn.webSearch">
            <span>·</span>
            <span>已开启网页检索</span>
          </template>
          <template v-if="props.turn.rewritten">
            <span>·</span>
            <span>已改写查询</span>
          </template>
          <template v-if="props.turn.reranked">
            <span>·</span>
            <span>已重排</span>
          </template>
        </div>

        <div class="feedback-bar">
          <div class="form-inline" style="gap: 8px">
            <button
              type="button"
              class="btn btn-sm"
              :class="props.turn.feedback?.rating === 'up' ? 'btn-primary' : 'btn-ghost'"
              :disabled="props.savingFeedback"
              :data-testid="`feedback-up-${props.turn.id}`"
              @click="emit('upvote', props.turn.id)"
            >
              点赞
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="props.turn.feedback?.rating === 'down' ? 'btn-danger' : 'btn-ghost'"
              :disabled="props.savingFeedback"
              :data-testid="`feedback-down-${props.turn.id}`"
              @click="emit('toggleDown', props.turn.id)"
            >
              点踩
            </button>
            <span
              v-if="props.turn.feedback"
              class="badge"
              :class="props.turn.feedback.rating === 'up' ? 'badge-info' : 'badge-warn'"
              :data-testid="`feedback-badge-${props.turn.id}`"
            >
              {{ formatFeedbackBadge(props.turn.feedback) }}
            </span>
          </div>

          <div
            v-if="props.downEditing"
            class="form-inline"
            style="gap: 6px; margin-top: 8px"
            :data-testid="`feedback-reasons-${props.turn.id}`"
          >
            <button
              v-for="opt in FEEDBACK_REASON_OPTIONS"
              :key="opt.value"
              type="button"
              class="btn btn-sm"
              :class="{ 'btn-primary': props.turn.feedback?.rating === 'down' && props.turn.feedback?.reason === opt.value }"
              :disabled="props.savingFeedback"
              :data-testid="`feedback-reason-${props.turn.id}-${opt.value}`"
              @click="emit('downvote', props.turn.id, opt.value)"
            >
              {{ opt.label }}
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="props.savingFeedback"
              :data-testid="`feedback-reason-${props.turn.id}-none`"
              @click="emit('downvote', props.turn.id, '')"
            >
              仅点踩提交
            </button>
            <button
              type="button"
              class="btn btn-ghost btn-sm"
              @click="emit('cancelDown')"
            >
              取消
            </button>
          </div>

          <div v-if="props.feedbackError" class="alert alert-error" style="margin-top: 8px; margin-bottom: 0">
            {{ props.feedbackError }}
          </div>
        </div>
      </div>
    </div>
  </article>
</template>
