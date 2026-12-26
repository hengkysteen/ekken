<template>
  <table class="csv-table">
    <thead>
      <tr>
        <th v-for="(cell, ci) in rows[0]" :key="ci">{{ cell }}</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="(row, ri) in bodyRows" :key="ri">
        <td v-for="(cell, ci) in row" :key="ci">{{ cell }}</td>
      </tr>
    </tbody>
  </table>
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ rows: string[][]; limit?: number }>()
const bodyRows = computed(() => props.rows.slice(1, props.limit === undefined ? undefined : props.limit + 1))
</script>

<style scoped>
.csv-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.csv-table th,
.csv-table td {
  padding: 6px 10px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  border-right: 1px solid var(--el-border-color-lighter);
  text-align: left;
  white-space: nowrap;
}

.csv-table th {
  position: sticky;
  top: 0;
  background-color: var(--el-fill-color-light);
  font-weight: 600;
}
</style>
