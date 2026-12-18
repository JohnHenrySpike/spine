<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { apiFetch } from '../api'
import {
  ApiError,
  type OAuthAuthorizeInfoRep,
  type OAuthAuthorizeRep,
  type OAuthAuthorizeReq,
  type UsrMain,
} from '../types'

const props = defineProps<{
  currentUser: UsrMain
}>()

const emit = defineEmits<{
  (e: 'goHome'): void
}>()

function readAuthorizeParams(): OAuthAuthorizeReq {
  const sp = new URLSearchParams(window.location.search)
  return {
    response_type: sp.get('response_type') || '',
    client_id: sp.get('client_id') || '',
    redirect_uri: sp.get('redirect_uri') || '',
    state: sp.get('state') || '',
    code_challenge: sp.get('code_challenge') || '',
    code_challenge_method: sp.get('code_challenge_method') || '',
    scope: sp.get('scope') || '',
    resource: sp.get('resource') || '',
  }
}

const request = ref<OAuthAuthorizeReq>(readAuthorizeParams())
const info = ref<OAuthAuthorizeInfoRep | null>(null)
const loading = ref(true)
const errorMessage = ref('')
const deciding = ref<'' | 'allow' | 'deny'>('')
const redirecting = ref(false)

async function decide(approve: boolean) {
  deciding.value = approve ? 'allow' : 'deny'
  errorMessage.value = ''
  try {
    const rep = await apiFetch<OAuthAuthorizeRep>('/oauth/authorize', {
      method: 'POST',
      body: JSON.stringify({
        ...request.value,
        approve,
      }),
    })
    redirecting.value = true
    window.location.assign(rep.redirect_url)
  } catch (err) {
    errorMessage.value =
      err instanceof ApiError ? err.message : 'Не удалось завершить авторизацию OAuth'
    deciding.value = ''
  }
}

onMounted(async () => {
  try {
    info.value = await apiFetch<OAuthAuthorizeInfoRep>('/oauth/authorize/describe', {
      method: 'POST',
      body: JSON.stringify(request.value),
    })
  } catch (err) {
    errorMessage.value =
      err instanceof ApiError ? err.message : 'Некорректный запрос авторизации OAuth'
  } finally {
    loading.value = false
  }
})
</script>

<template>
  <div class="auth-wrapper">
    <div class="auth-card" style="max-width: 460px">
      <div style="display: flex; align-items: center; gap: 12px; margin-bottom: 18px">
        <img src="/mark.svg" alt="" class="brand-logo brand-logo-lg" />
        <div>
          <div style="font-weight: 700; font-size: 16px">Spine MCP</div>
          <div style="font-size: 12.5px; color: var(--text-muted)">
            Подключение AI-агента через OAuth 2.1
          </div>
        </div>
      </div>

      <Transition name="fade-fast" mode="out-in">
        <div v-if="loading || redirecting" class="empty-state" style="padding: 28px 0">
          <span class="boot-loader">
            <span class="spinner"></span>
            <span v-if="redirecting">
              Перенаправление обратно на <code class="mono">{{ info?.redirect_host }}</code>…
            </span>
            <span v-else>Проверка параметров подключения…</span>
          </span>
        </div>

        <div v-else-if="info">
          <p style="margin: 0 0 14px; font-size: 14.5px; line-height: 1.5">
            Приложение <strong>{{ info.client_name }}</strong> запрашивает доступ к MCP-серверу
            <strong>Spine</strong> от имени администратора
            <code class="mono">{{ props.currentUser.username }}</code>.
          </p>

          <div
            style="
              border: 1px solid var(--border);
              background: var(--bg);
              border-radius: var(--radius-sm);
              padding: 12px 14px;
              margin-bottom: 14px;
              font-size: 13px;
              display: flex;
              flex-direction: column;
              gap: 8px;
            "
          >
            <div>• Просмотр сервисов, Kubernetes discovery, статуса роутеров и метрик трафика.</div>
            <div>• Регистрация, обновление и удаление маршрутов с публикацией Snapshot.</div>
          </div>

          <p style="margin: 0 0 18px; font-size: 12.5px; color: var(--text-muted); line-height: 1.5">
            После подтверждения браузер вернётся на <code class="mono">{{ info.redirect_host }}</code>.
            Отключить приложение можно в любой момент в разделе «MCP».
          </p>

          <div style="display: flex; justify-content: flex-end; gap: 10px">
            <button
              type="button"
              class="btn"
              :disabled="Boolean(deciding)"
              @click="decide(false)"
            >
              {{ deciding === 'deny' ? 'Отклонение…' : 'Отклонить' }}
            </button>
            <button
              type="button"
              class="btn btn-primary"
              :disabled="Boolean(deciding)"
              @click="decide(true)"
            >
              {{ deciding === 'allow' ? 'Подключение…' : 'Разрешить' }}
            </button>
          </div>
        </div>
      </Transition>

      <div v-if="errorMessage" class="alert-error" style="margin-top: 14px; margin-bottom: 0">
        {{ errorMessage }}
      </div>

      <div v-if="!loading && !info" style="margin-top: 16px">
        <button type="button" class="btn" @click="emit('goHome')">
          Перейти в панель управления
        </button>
      </div>
    </div>
  </div>
</template>
