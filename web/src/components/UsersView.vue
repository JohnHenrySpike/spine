<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { apiFetch } from '../api'
import { ApiError, type UsrMain, toNum } from '../types'

// Без похожих символов (0/O, 1/l/I) и спецсимволов, которые мессенджеры трактуют как разметку (*, _).
const PASSWORD_ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'

function generatePassword(length = 16): string {
  const limit = 256 - (256 % PASSWORD_ALPHABET.length)
  const bytes = new Uint8Array(length * 2)
  let result = ''
  while (result.length < length) {
    crypto.getRandomValues(bytes)
    for (const byte of bytes) {
      if (byte < limit && result.length < length) {
        result += PASSWORD_ALPHABET[byte % PASSWORD_ALPHABET.length]
      }
    }
  }
  return result
}

const props = defineProps<{
  currentUser: UsrMain
}>()

const emit = defineEmits<{
  (e: 'toast', msg: string): void
  (e: 'profileUpdated'): void
}>()

const users = ref<UsrMain[]>([])
const loading = ref(false)
const listError = ref('')

const showUserModal = ref(false)
const editingUser = ref<UsrMain | null>(null)
const uName = ref('')
const uUsername = ref('')
const uPassword = ref('')
const passwordRevealed = ref(false)
const uIsAdmin = ref(true)
const uActive = ref(true)
const uSaving = ref(false)
const uErr = ref('')
const fallbackCredentials = ref('')

watch(uPassword, (v) => {
  if (!v) passwordRevealed.value = false
})

const submitLabel = computed(() => {
  const action = editingUser.value ? 'Сохранить' : 'Создать'
  return uPassword.value ? `${action} и скопировать` : action
})

async function loadUsers() {
  loading.value = true
  listError.value = ''
  try {
    const rep = await apiFetch<{ results: UsrMain[] }>(
      '/usr?list_params.page=0&list_params.page_size=200&list_params.with_total_count=true',
    )
    users.value = rep.results || []
  } catch (err) {
    listError.value =
      err instanceof ApiError ? err.message : 'Не удалось загрузить список пользователей'
  } finally {
    loading.value = false
  }
}

function openCreateUser() {
  editingUser.value = null
  uName.value = ''
  uUsername.value = ''
  uPassword.value = ''
  passwordRevealed.value = false
  uIsAdmin.value = true
  uActive.value = true
  uErr.value = ''
  showUserModal.value = true
}

function openEditUser(u: UsrMain) {
  editingUser.value = u
  uName.value = u.name
  uUsername.value = u.username
  uPassword.value = ''
  passwordRevealed.value = false
  uIsAdmin.value = u.is_admin
  uActive.value = u.active
  uErr.value = ''
  showUserModal.value = true
}

function fillGeneratedPassword() {
  uPassword.value = generatePassword()
  passwordRevealed.value = true
}

async function copyCredentials(username: string, password: string, savedMsg: string) {
  const text = [window.location.origin, `Логин: ${username}`, `Пароль: ${password}`].join('\n')
  try {
    await navigator.clipboard.writeText(text)
    emit('toast', `${savedMsg} · ссылка, логин и пароль скопированы`)
  } catch {
    emit('toast', savedMsg)
    // Форма уже закрыта, а сохранённый пароль обратно не прочитать — показываем для ручного копирования.
    fallbackCredentials.value = text
  }
}

async function copyFallbackCredentials() {
  if (!fallbackCredentials.value) return
  try {
    await navigator.clipboard.writeText(fallbackCredentials.value)
    fallbackCredentials.value = ''
    emit('toast', 'Ссылка, логин и пароль скопированы')
  } catch {
    emit('toast', 'Буфер обмена недоступен — скопируйте текст вручную')
  }
}

async function saveUser() {
  uErr.value = ''
  uSaving.value = true
  try {
    const username = uUsername.value.trim()
    const password = uPassword.value
    const body: Record<string, unknown> = {
      name: uName.value.trim(),
      username,
      is_admin: uIsAdmin.value,
      active: uActive.value,
    }
    if (password) {
      body.password = password
    }

    const isEdit = editingUser.value !== null
    const editedSelf = isEdit && toNum(editingUser.value!.id) === toNum(props.currentUser.id)

    if (editingUser.value) {
      await apiFetch(`/usr/${toNum(editingUser.value.id)}`, {
        method: 'PUT',
        body: JSON.stringify(body),
      })
    } else {
      await apiFetch('/usr', {
        method: 'POST',
        body: JSON.stringify(body),
      })
    }

    const savedMsg = isEdit ? 'Пользователь обновлён' : 'Пользователь создан'
    showUserModal.value = false

    if (password) {
      await copyCredentials(username, password, savedMsg)
    } else {
      emit('toast', savedMsg)
    }

    await loadUsers()
    if (editedSelf) {
      emit('profileUpdated')
    }
  } catch (err) {
    uErr.value = err instanceof ApiError ? err.message : 'Ошибка сохранения'
  } finally {
    uSaving.value = false
  }
}

async function deleteUser(u: UsrMain) {
  if (!confirm(`Удалить пользователя ${u.username}?`)) return
  try {
    await apiFetch(`/usr/${toNum(u.id)}`, { method: 'DELETE' })
    emit('toast', 'Пользователь удалён')
    await loadUsers()
  } catch (err) {
    emit('toast', err instanceof ApiError ? err.message : 'Ошибка удаления')
  }
}

function onKeyDown(ev: KeyboardEvent) {
  if (ev.key !== 'Escape') return
  if (fallbackCredentials.value) {
    fallbackCredentials.value = ''
  } else if (showUserModal.value && !uSaving.value) {
    showUserModal.value = false
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeyDown)
  void loadUsers()
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeyDown)
})
</script>

<template>
  <div>
    <div class="page-header">
      <div>
        <h1 class="page-title">Пользователи</h1>
        <p class="page-subtitle">Управление учётными записями Control Plane</p>
      </div>
      <button v-if="currentUser.is_admin" class="btn btn-primary" @click="openCreateUser">
        + Добавить пользователя
      </button>
    </div>

    <div class="card">
      <div v-if="listError" class="alert-error">{{ listError }}</div>
      <div v-if="loading && users.length === 0" class="empty-state">Загрузка...</div>
      <div v-else-if="users.length === 0" class="empty-state">Список пользователей пуст.</div>
      <div v-else class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>ID</th>
              <th>Логин</th>
              <th>Имя</th>
              <th>Роль</th>
              <th>Статус</th>
              <th v-if="currentUser.is_admin" style="text-align: right">Действия</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="u in users" :key="String(u.id)">
              <td class="mono">{{ u.id }}</td>
              <td class="mono" style="font-weight: 600">{{ u.username }}</td>
              <td>{{ u.name || '—' }}</td>
              <td>
                <span :class="['badge', u.is_admin ? 'badge-purple' : 'badge-muted']">
                  {{ u.is_admin ? 'Admin' : 'Viewer' }}
                </span>
              </td>
              <td>
                <span :class="['badge', u.active ? 'badge-green' : 'badge-red']">
                  {{ u.active ? 'Active' : 'Blocked' }}
                </span>
              </td>
              <td v-if="currentUser.is_admin" style="text-align: right; white-space: nowrap">
                <button class="btn btn-sm" style="margin-right: 6px" @click="openEditUser(u)">
                  Изменить
                </button>
                <button
                  v-if="toNum(u.id) !== toNum(currentUser.id)"
                  class="btn btn-sm btn-danger"
                  @click="deleteUser(u)"
                >
                  Удалить
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <Transition name="modal">
      <div
        v-if="showUserModal"
        class="modal-backdrop"
        @mousedown.self="!uSaving && (showUserModal = false)"
      >
      <div class="modal" style="max-width: 480px">
        <h2 class="modal-title">
          {{ editingUser ? `Пользователь ${editingUser.username}` : 'Новый пользователь' }}
        </h2>
        <div v-if="uErr" class="alert-error">{{ uErr }}</div>
        <form style="display: flex; flex-direction: column; gap: 13px" @submit.prevent="saveUser">
          <div class="form-field">
            <label>Логин</label>
            <input v-model="uUsername" class="input mono" autocomplete="off" required />
          </div>
          <div class="form-field">
            <label>Имя</label>
            <input v-model="uName" class="input" autocomplete="off" />
          </div>
          <div class="form-field">
            <label>{{
              editingUser ? 'Новый пароль (оставьте пустым, чтобы не менять)' : 'Пароль'
            }}</label>
            <div class="password-row">
              <div class="password-input-wrap">
                <input
                  v-model="uPassword"
                  :class="['input', 'password-input', passwordRevealed ? 'mono' : '']"
                  :type="passwordRevealed ? 'text' : 'password'"
                  :placeholder="editingUser ? 'Без изменений' : ''"
                  :required="!editingUser"
                  minlength="6"
                  autocomplete="new-password"
                />
                <button
                  v-if="uPassword"
                  type="button"
                  class="password-toggle"
                  :title="passwordRevealed ? 'Скрыть пароль' : 'Показать пароль'"
                  @click="passwordRevealed = !passwordRevealed"
                >
                  <svg
                    v-if="passwordRevealed"
                    width="16"
                    height="16"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path
                      d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94"
                    />
                    <path
                      d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19"
                    />
                    <path d="M14.12 14.12a3 3 0 1 1-4.24-4.24" />
                    <line x1="1" y1="1" x2="23" y2="23" />
                  </svg>
                  <svg
                    v-else
                    width="16"
                    height="16"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                    <circle cx="12" cy="12" r="3" />
                  </svg>
                </button>
              </div>
              <button
                type="button"
                class="btn dice-btn"
                style="white-space: nowrap"
                :disabled="uSaving"
                @click="fillGeneratedPassword"
              >
                <svg
                  width="15"
                  height="15"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="2"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <rect x="3" y="3" width="18" height="18" rx="3" ry="3" />
                  <circle cx="8.5" cy="8.5" r="1" fill="currentColor" />
                  <circle cx="15.5" cy="8.5" r="1" fill="currentColor" />
                  <circle cx="12" cy="12" r="1" fill="currentColor" />
                  <circle cx="8.5" cy="15.5" r="1" fill="currentColor" />
                  <circle cx="15.5" cy="15.5" r="1" fill="currentColor" />
                </svg>
                Сгенерировать
              </button>
            </div>
          </div>
          <div style="display: flex; gap: 20px">
            <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
              <input v-model="uIsAdmin" type="checkbox" /> Администратор
            </label>
            <label style="display: flex; align-items: center; gap: 6px; cursor: pointer">
              <input v-model="uActive" type="checkbox" /> Активен
            </label>
          </div>
          <div style="display: flex; justify-content: flex-end; gap: 10px; margin-top: 8px">
            <button type="button" class="btn" :disabled="uSaving" @click="showUserModal = false">
              Отмена
            </button>
            <button
              type="submit"
              class="btn btn-primary"
              :disabled="uSaving"
              :title="uPassword ? 'Также скопирует ссылку, логин и пароль' : undefined"
            >
              {{ submitLabel }}
            </button>
          </div>
        </form>
      </div>
      </div>
    </Transition>

    <Transition name="modal">
      <div
        v-if="fallbackCredentials"
        class="modal-backdrop"
        @mousedown.self="fallbackCredentials = ''"
      >
        <div class="modal" style="max-width: 440px">
          <h2 class="modal-title">Скопируйте данные для входа вручную</h2>
          <pre class="mono credentials-pre">{{ fallbackCredentials }}</pre>
          <div style="display: flex; justify-content: flex-end; gap: 10px; margin-top: 14px">
            <button type="button" class="btn" @click="copyFallbackCredentials">Копировать</button>
            <button type="button" class="btn btn-primary" @click="fallbackCredentials = ''">
              Готово
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.password-row {
  display: flex;
  gap: 8px;
  align-items: stretch;
}

.password-input-wrap {
  position: relative;
  flex: 1;
  display: flex;
}

.password-input {
  width: 100%;
  padding-right: 36px;
}

.password-toggle {
  position: absolute;
  right: 6px;
  top: 50%;
  transform: translateY(-50%);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  transition: color 0.14s, background 0.14s;
}

.password-toggle:hover {
  color: var(--text);
  background: var(--bg-hover);
}

.dice-btn svg {
  transition: transform 0.24s var(--ease-out);
}

.dice-btn:hover:not(:disabled) svg {
  transform: rotate(15deg);
}

.dice-btn:active:not(:disabled) svg {
  transform: rotate(105deg);
}

.credentials-pre {
  margin: 0;
  padding: 12px;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  user-select: all;
}
</style>
