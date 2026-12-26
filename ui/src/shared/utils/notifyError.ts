import { ElMessage } from 'element-plus'
import { h } from 'vue'
import { getErrorMessage } from './getErrorMessage'

export function notifyError(error: unknown, fallback: string, title?: string) {
  const detail = getErrorMessage(error, fallback)
  if (!title) {
    ElMessage.error(detail)
    return
  }

  ElMessage.error({
    message: h('span', { style: { whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' } }, [
      h('strong', title),
      h('br'),
      detail,
    ]),
    duration: 5000,
  })
}
