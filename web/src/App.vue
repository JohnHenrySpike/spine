<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { apiFetch, setUnauthorizedListener } from './api'
import AuthView from './components/AuthView.vue'
import McpView from './components/McpView.vue'
import OAuthAuthorizeView from './components/OAuthAuthorizeView.vue'
import RoutersView from './components/RoutersView.vue'
import ServicesView from './components/ServicesView.vue'
import TopologyView from './components/TopologyView.vue'
import UsersView from './components/UsersView.vue'
import { ApiError, type SnapshotVersionRep, type UsrMain, toNum } from './types'

type PageKey = 'services' | 'topology' | 'routers' | 'users' | 'mcp' | 'oauth-authorize'

function routeFromPathname(pathname: string): PageKey {
  if (pathname.startsWith('/oauth/authorize')) return 'oauth-authorize'
  if (pathname.startsWith('/topology')) return 'topology'
  if (pathname.startsWith('/routers')) return 'routers'
  if (pathname.startsWith('/users')) return 'users'
  if (pathname.startsWith('/mcp')) return 'mcp'
  return 'services'
}

const bootLoading = ref(true)
const currentUser = ref<UsrMain | null>(null)
const currentPage = ref<PageKey>(routeFromPathname(window.location.pathname))
const snapshotVersion = ref(0)
const snapshotHash = ref('')
const spineDomain = ref('spine.internal')

const userMenuRef = ref<HTMLElement | null>(null)
const userMenuOpen = ref(false)

const showProfileModal = ref(false)
const profileName = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const profileSaving = ref(false)
const profileErr = ref('')

const toastMsg = ref('')
const toastKey = ref(0)
let toastTimer: ReturnType<typeof setTimeout> | null = null

function showToast(msg: string) {
  toastMsg.value = msg
  toastKey.value++
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    toastMsg.value = ''
  }, 2800)
}

function navigate(page: Exclude<PageKey, 'oauth-authorize'>) {
  currentPage.value = page
  const targetPath = `/${page}`
  if (window.location.pathname !== targetPath || window.location.search !== '') {
    window.history.pushState({}, '', targetPath)
  }
}

function onPopState() {
  currentPage.value = routeFromPathname(window.location.pathname)
}

function onDocMouseDown(ev: MouseEvent) {
  if (!userMenuOpen.value) return
  if (userMenuRef.value && !userMenuRef.value.contains(ev.target as Node)) {
    userMenuOpen.value = false
  }
}

function onDocKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'Escape') {
    userMenuOpen.value = false
    if (showProfileModal.value && !profileSaving.value) {
      showProfileModal.value = false
    }
  }
}

async function refreshSnapshotMeta() {
  try {
    const snap = await apiFetch<SnapshotVersionRep>('/snapshot/version', {}, true)
    snapshotVersion.value = toNum(snap.version)
    snapshotHash.value = snap.hash || ''
    if (snap.spine_domain) spineDomain.value = snap.spine_domain
  } catch {
    // ignore
  }
}

async function refreshProfile() {
  try {
    currentUser.value = await apiFetch<UsrMain>('/usr/profile', {}, true)
  } catch {
    // ignore
  }
}

async function checkSession() {
  bootLoading.value = true
  try {
    const profile = await apiFetch<UsrMain>('/usr/profile', {}, true)
    currentUser.value = profile
    await refreshSnapshotMeta()
  } catch {
    currentUser.value = null
  } finally {
    bootLoading.value = false
  }
}

function openProfileModal() {
  userMenuOpen.value = false
  profileName.value = currentUser.value?.name || ''
  currentPassword.value = ''
  newPassword.value = ''
  profileErr.value = ''
  showProfileModal.value = true
}

async function saveProfile() {
  profileErr.value = ''
  profileSaving.value = true
  try {
    const body: Record<string, unknown> = {
      name: profileName.value.trim(),
    }
    if (newPassword.value) {
      body.password = newPassword.value
      body.current_password = currentPassword.value
    }
    await apiFetch('/usr/profile', {
      method: 'PUT',
      body: JSON.stringify(body),
    })
    currentPassword.value = ''
    newPassword.value = ''
    showProfileModal.value = false
    showToast('Профиль обновлён')
    await refreshProfile()
  } catch (err) {
    profileErr.value = err instanceof ApiError ? err.message : 'Ошибка обновления профиля'
  } finally {
    profileSaving.value = false
  }
}

async function logout() {
  userMenuOpen.value = false
  showProfileModal.value = false
  try {
    await apiFetch('/usr/logout', { method: 'POST' }, true)
  } finally {
    currentUser.value = null
  }
}

onMounted(() => {
  setUnauthorizedListener(() => {
    currentUser.value = null
  })
  window.addEventListener('popstate', onPopState)
  document.addEventListener('mousedown', onDocMouseDown)
  document.addEventListener('keydown', onDocKeyDown)
  void checkSession()
})

onUnmounted(() => {
  window.removeEventListener('popstate', onPopState)
  document.removeEventListener('mousedown', onDocMouseDown)
  document.removeEventListener('keydown', onDocKeyDown)
})
</script>

<template>
  <Transition name="fade-fast" mode="out-in">
    <div v-if="bootLoading" class="auth-wrapper">
      <div class="boot-loader">
        <span class="spinner"></span>
        <span>Загрузка Spine Control Plane...</span>
      </div>
    </div>

    <AuthView v-else-if="!currentUser" @authenticated="checkSession" />

    <OAuthAuthorizeView
      v-else-if="currentPage === 'oauth-authorize'"
      :current-user="currentUser"
      @go-home="navigate('services')"
    />

    <div v-else class="app-shell">
      <header class="topbar">
        <div class="topbar-left">
          <div class="brand" style="cursor: pointer" @click="navigate('services')">
            <img src="/mark.svg" alt="" class="brand-logo" />
            <span>Spine</span>
          </div>

          <nav class="nav-tabs">
            <button
              :class="['nav-tab', currentPage === 'services' ? 'active' : '']"
              @click="navigate('services')"
            >
              Сервисы
            </button>
            <button
              :class="['nav-tab', currentPage === 'topology' ? 'active' : '']"
              @click="navigate('topology')"
            >
              Карта вызовов и метрики
            </button>
            <button
              :class="['nav-tab', currentPage === 'routers' ? 'active' : '']"
              @click="navigate('routers')"
            >
              Роутеры
            </button>
            <button
              :class="['nav-tab', currentPage === 'users' ? 'active' : '']"
              @click="navigate('users')"
            >
              Пользователи
            </button>
            <button
              v-if="currentUser.is_admin"
              :class="['nav-tab', currentPage === 'mcp' ? 'active' : '']"
              @click="navigate('mcp')"
            >
              MCP
            </button>
          </nav>
        </div>

        <div class="topbar-right">
          <span
            :key="snapshotVersion"
            class="badge badge-blue mono snapshot-badge"
            title="Текущая версия Snapshot в Control Plane"
          >
            Snapshot v{{ snapshotVersion }}
          </span>
          <span class="mono" style="color: var(--text-muted); font-size: 12px">
            *.{{ spineDomain }}
          </span>
          <span style="color: var(--border-strong)">|</span>

          <div ref="userMenuRef" class="user-menu">
            <button
              type="button"
              :class="['user-menu-btn', userMenuOpen ? 'open' : '']"
              @click="userMenuOpen = !userMenuOpen"
            >
              <span>{{ currentUser.name || currentUser.username }}</span>
              <span class="user-menu-caret">
                <svg
                  width="13"
                  height="13"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="2.3"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="m6 9 6 6 6-6" />
                </svg>
              </span>
            </button>

            <Transition name="dropdown">
              <div v-if="userMenuOpen" class="user-dropdown">
                <div class="user-dropdown-header">
                  <div style="font-weight: 600; font-size: 13px">
                    {{ currentUser.name || currentUser.username }}
                  </div>
                  <div class="mono" style="color: var(--text-muted); font-size: 11.5px">
                    @{{ currentUser.username }}
                  </div>
                </div>
                <button type="button" class="user-dropdown-item" @click="openProfileModal">
                  Мой профиль
                </button>
                <button type="button" class="user-dropdown-item danger" @click="logout">
                  Выйти
                </button>
              </div>
            </Transition>
          </div>
        </div>
      </header>

      <main class="main-container">
        <Transition name="page" mode="out-in">
          <ServicesView
            v-if="currentPage === 'services'"
            :is-admin="currentUser.is_admin"
            :default-domain="spineDomain"
            @toast="showToast"
            @changed="refreshSnapshotMeta"
          />
          <TopologyView v-else-if="currentPage === 'topology'" />
          <RoutersView v-else-if="currentPage === 'routers'" />
          <UsersView
            v-else-if="currentPage === 'users'"
            :current-user="currentUser"
            @toast="showToast"
            @profile-updated="refreshProfile"
          />
          <McpView
            v-else-if="currentPage === 'mcp'"
            :current-user="currentUser"
            @toast="showToast"
          />
        </Transition>
      </main>

      <Transition name="modal">
        <div
          v-if="showProfileModal"
          class="modal-backdrop"
          @mousedown.self="!profileSaving && (showProfileModal = false)"
        >
          <div class="modal" style="max-width: 460px">
            <h2 class="modal-title">
              Мой профиль (<code class="mono">{{ currentUser.username }}</code>)
            </h2>
            <div v-if="profileErr" class="alert-error">{{ profileErr }}</div>
            <form
              style="display: flex; flex-direction: column; gap: 13px"
              @submit.prevent="saveProfile"
            >
              <div class="form-field">
                <label>Отображаемое имя</label>
                <input v-model="profileName" class="input" type="text" />
              </div>
              <div class="form-field">
                <label>Текущий пароль (для смены)</label>
                <input
                  v-model="currentPassword"
                  class="input"
                  type="password"
                  :required="Boolean(newPassword)"
                  autocomplete="current-password"
                />
              </div>
              <div class="form-field">
                <label>Новый пароль (мин. 6 символов)</label>
                <input
                  v-model="newPassword"
                  class="input"
                  type="password"
                  minlength="6"
                  autocomplete="new-password"
                />
              </div>
              <div style="display: flex; justify-content: flex-end; gap: 10px; margin-top: 8px">
                <button type="button" class="btn" @click="showProfileModal = false">Отмена</button>
                <button type="submit" class="btn btn-primary" :disabled="profileSaving">
                  Сохранить
                </button>
              </div>
            </form>
          </div>
        </div>
      </Transition>

      <Transition name="toast" mode="out-in">
        <div v-if="toastMsg" :key="toastKey" class="toast">{{ toastMsg }}</div>
      </Transition>
    </div>
  </Transition>
</template>
