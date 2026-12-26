<template>
  <el-form-item label="Tags">
    <el-space direction="vertical" fill :size="8">
      <el-space v-if="tags.length" :size="4" wrap>
        <el-tag v-for="tag in tags" :key="tag" closable size="small" @close="removeTag(tag)">{{ tag }}</el-tag>
      </el-space>
      <el-input :model-value="draft" placeholder="tags" @update:model-value="updateDraft" @keydown.enter.prevent="addTag">
        <template #append>
          <el-button :disabled="!draft.trim()" @click="addTag">Add</el-button>
        </template>
      </el-input>
    </el-space>
  </el-form-item>
</template>

<script setup lang="ts">
import { appendTag, sanitizeTagInput } from '../utils/credentials'

const tags = defineModel<string[]>({ required: true })
const draft = defineModel<string>('draft', { required: true })

function updateDraft(value: string) {
  draft.value = sanitizeTagInput(value)
}

function addTag() {
  const nextTags = appendTag(tags.value, draft.value)
  if (nextTags === tags.value) return
  tags.value = nextTags
  draft.value = ''
}

function removeTag(tag: string) {
  tags.value = tags.value.filter(value => value !== tag)
}
</script>
