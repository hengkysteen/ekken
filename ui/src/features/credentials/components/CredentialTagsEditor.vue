<template>
  <el-form-item label="Tags">
    <el-input-tag
      :model-value="tags"
      placeholder="Add tag"
      save-on-blur
      @update:model-value="updateTags"
    />
  </el-form-item>
</template>

<script setup lang="ts">
import { appendTag } from '../utils/credentials'

const tags = defineModel<string[]>({ required: true })

function updateTags(next: string[]) {
  let normalized: string[] = []
  for (const item of next) {
    normalized = appendTag(normalized, item)
  }
  tags.value = normalized
}
</script>
