<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { apiFetch } from '../api'
import {
  ApiError,
  type MonitoringEdge,
  type MonitoringSeriesRep,
  type MonitoringTopologyRep,
  toNum,
} from '../types'

const windowVal = ref<'5m' | '15m' | '1h' | '24h'>('1h')
const loading = ref(false)
const loadError = ref('')
const topology = ref<MonitoringTopologyRep | null>(null)
const series = ref<MonitoringSeriesRep | null>(null)
const selectedCaller = ref('')
const selectedTarget = ref('')

let timer: ReturnType<typeof setInterval> | null = null

async function loadAll() {
  loading.value = true
  try {
    const topo = await apiFetch<MonitoringTopologyRep>(
      `/monitoring/topology?window=${windowVal.value}`,
    )
    topology.value = topo
    loadError.value = ''

    if (topo.prometheus_configured && topo.prometheus_available) {
      const sp = new URLSearchParams({ window: windowVal.value })
      if (selectedCaller.value) sp.set('caller', selectedCaller.value)
      if (selectedTarget.value) sp.set('target', selectedTarget.value)
      series.value = await apiFetch<MonitoringSeriesRep>(`/monitoring/series?${sp.toString()}`)
    } else {
      series.value = null
    }
  } catch (err) {
    loadError.value =
      err instanceof ApiError ? err.message : 'Не удалось загрузить данные мониторинга'
  } finally {
    loading.value = false
  }
}

function selectEdge(edge: MonitoringEdge) {
  if (selectedCaller.value === edge.caller && selectedTarget.value === edge.target) {
    selectedCaller.value = ''
    selectedTarget.value = ''
  } else {
    selectedCaller.value = edge.caller
    selectedTarget.value = edge.target
  }
  void loadAll()
}

function clearFilter() {
  selectedCaller.value = ''
  selectedTarget.value = ''
  void loadAll()
}

function truncateLabel(name: string, maxLen = 22): string {
  return name.length > maxLen ? `${name.slice(0, maxLen - 1)}…` : name
}

// Координаты узлов интерактивного SVG-графа связей caller -> target
const graphLayout = computed(() => {
  const edges = topology.value?.edges || []
  const callers = Array.from(new Set(edges.map((e) => e.caller)))
  const targets = Array.from(new Set(edges.map((e) => e.target)))

  const headerHeight = 28
  const maxRows = Math.max(callers.length, targets.length, 1)
  const bodyHeight = Math.max(196, maxRows * 64 + 24)
  const height = headerHeight + bodyHeight
  const width = 860

  const callerPos = new Map<string, number>()
  callers.forEach((c, i) => {
    const step = bodyHeight / (callers.length + 1)
    callerPos.set(c, headerHeight + Math.round(step * (i + 1)))
  })

  const targetPos = new Map<string, number>()
  targets.forEach((t, i) => {
    const step = bodyHeight / (targets.length + 1)
    targetPos.set(t, headerHeight + Math.round(step * (i + 1)))
  })

  const pairCounts = new Map<string, number>()
  edges.forEach((e) => {
    const key = `${e.caller}\0${e.target}`
    pairCounts.set(key, (pairCounts.get(key) || 0) + 1)
  })
  const pairSeen = new Map<string, number>()

  const maxRps = Math.max(...edges.map((e) => e.rps), 0.001)

  const links = edges.map((e, index) => {
    const pairKey = `${e.caller}\0${e.target}`
    const countInPair = pairCounts.get(pairKey) || 1
    const idxInPair = pairSeen.get(pairKey) || 0
    pairSeen.set(pairKey, idxInPair + 1)

    const pairOffset = (idxInPair - (countInPair - 1) / 2) * 14
    const y1 = (callerPos.get(e.caller) || 70) + pairOffset
    const y2 = (targetPos.get(e.target) || 70) + pairOffset
    const x1 = 220
    const x2 = 637
    const cx1 = x1 + 165
    const cx2 = x2 - 165

    const strokeW = 1.6 + (e.rps / maxRps) * 4.2
    const active =
      (!selectedCaller.value && !selectedTarget.value) ||
      (selectedCaller.value === e.caller && selectedTarget.value === e.target)

    const isErr = e.error_rate > 0.05
    const color = isErr ? '#ef4444' : e.protocol === 'grpc' ? '#8b5cf6' : '#3b82f6'
    const markerId = isErr ? 'arrow-red' : e.protocol === 'grpc' ? 'arrow-purple' : 'arrow-blue'

    let t = 0.5
    if (countInPair > 1) {
      t = idxInPair % 2 === 0 ? 0.42 : 0.58
    } else if (y1 < y2) {
      t = 0.42
    } else if (y1 > y2) {
      t = 0.58
    }
    const mt = 1 - t
    const labelX =
      mt * mt * mt * x1 + 3 * mt * mt * t * cx1 + 3 * mt * t * t * cx2 + t * t * t * x2
    const labelY =
      mt * mt * mt * y1 + 3 * mt * mt * t * y1 + 3 * mt * t * t * y2 + t * t * t * y2

    const label = `${e.protocol.toUpperCase()} ${e.rps.toFixed(2)} rps (${fmtMs(e.p95_upstream_ms)})`
    const labelW = Math.round(label.length * 6.7 + 16)

    return {
      key: `${e.caller}-${e.target}-${e.protocol}-${index}`,
      edge: e,
      path: `M ${x1} ${y1} C ${cx1} ${y1}, ${cx2} ${y2}, ${x2} ${y2}`,
      label,
      labelX,
      labelY,
      labelW,
      strokeW,
      color,
      markerId,
      active,
    }
  })

  // Разводим пересекающиеся подписи по вертикали, чтобы текст на рёбрах не слипался
  for (let pass = 0; pass < 4; pass++) {
    for (let i = 0; i < links.length; i++) {
      for (let j = i + 1; j < links.length; j++) {
        const a = links[i]
        const b = links[j]
        if (Math.abs(a.labelX - b.labelX) < (a.labelW + b.labelW) / 2 + 6) {
          const dy = b.labelY - a.labelY
          if (Math.abs(dy) < 22) {
            const shift = (22 - Math.abs(dy)) / 2
            const dir = dy >= 0 ? 1 : -1
            a.labelY = Math.max(headerHeight + 12, Math.min(height - 12, a.labelY - dir * shift))
            b.labelY = Math.max(headerHeight + 12, Math.min(height - 12, b.labelY + dir * shift))
          }
        }
      }
    }
  }

  // Активные рёбра рисуем поверх приглушённых
  links.sort((a, b) => Number(a.active) - Number(b.active))

  return {
    width,
    height,
    callers: callers.map((name) => ({
      name,
      shortName: truncateLabel(name),
      y: callerPos.get(name) || 70,
    })),
    targets: targets.map((name) => ({
      name,
      shortName: truncateLabel(name),
      y: targetPos.get(name) || 70,
    })),
    links,
  }
})

function buildPolyline(vals: number[], width: number, height: number, maxVal: number): string {
  if (vals.length === 0) return ''
  const denom = maxVal > 0 ? maxVal : 1
  return vals
    .map((v, idx) => {
      const x = vals.length === 1 ? width / 2 : (idx / (vals.length - 1)) * width
      const y = height - Math.min(v / denom, 1) * (height - 12) - 6
      return `${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')
}

const rpsChart = computed(() => {
  const pts = series.value?.rps_points || []
  const okVals = pts.map((p) => p.ok_rps)
  const errVals = pts.map((p) => p.err_rps)
  const maxVal = Math.max(...okVals, ...errVals, 0.1) * 1.15
  return {
    hasData: pts.length > 1,
    maxLabel: maxVal.toFixed(2) + ' rps',
    okLine: buildPolyline(okVals, 560, 140, maxVal),
    errLine: buildPolyline(errVals, 560, 140, maxVal),
    firstTime: pts.length ? formatTs(toNum(pts[0].ts_unix)) : '',
    lastTime: pts.length ? formatTs(toNum(pts[pts.length - 1].ts_unix)) : '',
  }
})

const latencyChart = computed(() => {
  const pts = series.value?.latency_points || []
  const p95Up = pts.map((p) => p.p95_upstream_ms)
  const p50Up = pts.map((p) => p.p50_upstream_ms)
  const p95Ov = pts.map((p) => p.p95_overhead_ms)
  const maxVal = Math.max(...p95Up, ...p50Up, ...p95Ov, 0.5) * 1.15
  return {
    hasData: pts.length > 1,
    maxLabel: maxVal.toFixed(2) + ' ms',
    p95UpLine: buildPolyline(p95Up, 560, 140, maxVal),
    p50UpLine: buildPolyline(p50Up, 560, 140, maxVal),
    p95OvLine: buildPolyline(p95Ov, 560, 140, maxVal),
    firstTime: pts.length ? formatTs(toNum(pts[0].ts_unix)) : '',
    lastTime: pts.length ? formatTs(toNum(pts[pts.length - 1].ts_unix)) : '',
  }
})

function formatTs(unixSec: number): string {
  if (!unixSec) return ''
  const d = new Date(unixSec * 1000)
  return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

function fmtMs(v: number | undefined): string {
  if (!v) return '0.00 ms'
  return v < 1 ? `${v.toFixed(3)} ms` : `${v.toFixed(2)} ms`
}

onMounted(() => {
  void loadAll()
  timer = setInterval(() => {
    void loadAll()
  }, 10000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div>
    <div class="page-header">
      <div>
        <h1 class="page-title">Карта межсервисных вызовов и наблюдаемость</h1>
        <p class="page-subtitle">
          Живой трафик <code class="mono">caller → target</code> по данным Prometheus, раздельное
          измерение задержки сервиса и накладных расходов шины
        </p>
      </div>
      <div class="toolbar-group">
        <button
          v-for="w in (['5m', '15m', '1h', '24h'] as const)"
          :key="w"
          :class="['btn', windowVal === w ? 'btn-primary' : '']"
          @click="
            windowVal = w;
            loadAll()
          "
        >
          {{ w }}
        </button>
        <button class="btn" @click="loadAll">{{ loading ? '...' : 'Обновить' }}</button>
      </div>
    </div>

    <div v-if="loadError" class="alert-error">{{ loadError }}</div>

    <div v-if="loading && !topology" class="card">
      <div class="empty-state">Загрузка метрик...</div>
    </div>

    <div v-else-if="topology && !topology.prometheus_configured" class="alert-info">
      Переменная <code class="mono">PROMETHEUS_URL</code> не задана в <code class="mono">spine-core</code>.
      Метрики уже экспортируются каждым подом роутера на <code class="mono">:3003/metrics</code>;
      укажите <code class="mono">PROMETHEUS_URL</code> для отрисовки карты связей и графиков.
    </div>

    <div
      v-else-if="topology && !topology.prometheus_available"
      class="alert-error"
    >
      Не удалось получить метрики из Prometheus: {{ topology.error_message || 'сервер недоступен' }}
    </div>

    <template v-if="topology">
      <div class="kpi-grid">
        <div class="kpi-card">
          <div class="kpi-label">Суммарный трафик (RPS)</div>
          <div class="kpi-value">{{ (topology.summary?.total_rps || 0).toFixed(2) }} req/s</div>
          <div class="kpi-sub">
            In-flight сейчас: {{ Math.round(topology.summary?.active_requests || 0) }}
          </div>
        </div>

        <div class="kpi-card">
          <div class="kpi-label">Доля ошибок</div>
          <div
            class="kpi-value"
            :style="{
              color: (topology.summary?.error_rate || 0) > 0.01 ? 'var(--red)' : 'var(--green)',
            }"
          >
            {{ ((topology.summary?.error_rate || 0) * 100).toFixed(2) }}%
          </div>
          <div class="kpi-sub">
            Ошибок: {{ (topology.summary?.error_rps || 0).toFixed(3) }} req/s
          </div>
        </div>

        <div class="kpi-card">
          <div class="kpi-label">Upstream Duration (сервисы)</div>
          <div class="kpi-value">p95 {{ fmtMs(topology.summary?.p95_upstream_ms) }}</div>
          <div class="kpi-sub">
            p50 {{ fmtMs(topology.summary?.p50_upstream_ms) }} · p99
            {{ fmtMs(topology.summary?.p99_upstream_ms) }}
          </div>
        </div>

        <div class="kpi-card highlight">
          <div class="kpi-label">Proxy Overhead (сама шина Spine)</div>
          <div class="kpi-value" style="color: #34d399">
            p95 {{ fmtMs(topology.summary?.p95_overhead_ms) }}
          </div>
          <div class="kpi-sub">
            p50 {{ fmtMs(topology.summary?.p50_overhead_ms) }} · p99
            {{ fmtMs(topology.summary?.p99_overhead_ms) }}
          </div>
        </div>
      </div>

      <!-- Интерактивный граф связей -->
      <div class="card" style="margin-bottom: 18px">
        <div class="toolbar">
          <div style="font-weight: 600">Граф связей Caller → Target</div>
          <div v-if="selectedCaller || selectedTarget" class="toolbar-group">
            <span class="badge badge-blue mono">
              Фильтр: {{ selectedCaller }} → {{ selectedTarget }}
            </span>
            <button class="btn btn-sm" @click="clearFilter">Сбросить фильтр</button>
          </div>
        </div>

        <div v-if="topology.edges.length === 0" class="empty-state">
          За выбранное окно ({{ windowVal }}) вызовов через роутер ещё не зафиксировано.
        </div>

        <div v-else style="max-height: 520px; overflow: auto">
          <svg
            :viewBox="`0 0 ${graphLayout.width} ${graphLayout.height}`"
            style="width: 100%; min-width: 680px; height: auto; display: block"
          >
            <defs>
              <marker
                id="arrow-blue"
                viewBox="0 0 10 10"
                refX="8"
                refY="5"
                markerWidth="5"
                markerHeight="5"
                orient="auto-start-reverse"
              >
                <path d="M 0 1.5 L 9 5 L 0 8.5 z" fill="#3b82f6" />
              </marker>
              <marker
                id="arrow-purple"
                viewBox="0 0 10 10"
                refX="8"
                refY="5"
                markerWidth="5"
                markerHeight="5"
                orient="auto-start-reverse"
              >
                <path d="M 0 1.5 L 9 5 L 0 8.5 z" fill="#8b5cf6" />
              </marker>
              <marker
                id="arrow-red"
                viewBox="0 0 10 10"
                refX="8"
                refY="5"
                markerWidth="5"
                markerHeight="5"
                orient="auto-start-reverse"
              >
                <path d="M 0 1.5 L 9 5 L 0 8.5 z" fill="#ef4444" />
              </marker>
            </defs>

            <text
              x="120"
              y="18"
              text-anchor="middle"
              fill="#64748b"
              font-size="10.5"
              font-weight="600"
              letter-spacing="0.06em"
            >
              CALLER (ИСТОЧНИК)
            </text>
            <text
              x="740"
              y="18"
              text-anchor="middle"
              fill="#64748b"
              font-size="10.5"
              font-weight="600"
              letter-spacing="0.06em"
            >
              TARGET (НАЗНАЧЕНИЕ)
            </text>

            <g
              v-for="lnk in graphLayout.links"
              :key="lnk.key"
              :opacity="lnk.active ? 1 : 0.2"
              style="cursor: pointer"
              @click="selectEdge(lnk.edge)"
            >
              <path
                :d="lnk.path"
                fill="none"
                :stroke="lnk.color"
                :stroke-width="lnk.strokeW"
                stroke-opacity="0.9"
                :marker-end="`url(#${lnk.markerId})`"
              />
              <rect
                :x="lnk.labelX - lnk.labelW / 2"
                :y="lnk.labelY - 10"
                :width="lnk.labelW"
                height="20"
                rx="5"
                fill="#0b0f17"
                fill-opacity="0.9"
                :stroke="lnk.color"
                stroke-opacity="0.45"
                stroke-width="1"
              />
              <text
                :x="lnk.labelX"
                :y="lnk.labelY"
                text-anchor="middle"
                dominant-baseline="central"
                fill="#e6edf7"
                font-size="11"
                font-family="monospace"
              >
                {{ lnk.label }}
              </text>
            </g>

            <g v-for="c in graphLayout.callers" :key="`c-${c.name}`">
              <title>{{ c.name }}</title>
              <rect
                x="20"
                :y="c.y - 18"
                width="200"
                height="36"
                rx="7"
                fill="#121826"
                stroke="#3b82f6"
                stroke-width="1.4"
              />
              <text
                x="120"
                :y="c.y"
                text-anchor="middle"
                dominant-baseline="central"
                fill="#e6edf7"
                font-size="12.5"
                font-family="monospace"
              >
                {{ c.shortName }}
              </text>
            </g>

            <g v-for="tg in graphLayout.targets" :key="`t-${tg.name}`">
              <title>{{ tg.name }}</title>
              <rect
                x="640"
                :y="tg.y - 18"
                width="200"
                height="36"
                rx="7"
                fill="#121826"
                stroke="#10b981"
                stroke-width="1.4"
              />
              <text
                x="740"
                :y="tg.y"
                text-anchor="middle"
                dominant-baseline="central"
                fill="#e6edf7"
                font-size="12.5"
                font-family="monospace"
              >
                {{ tg.shortName }}
              </text>
            </g>
          </svg>
        </div>
      </div>

      <!-- Векторные графики временных рядов -->
      <div
        v-if="series && series.prometheus_available"
        style="
          display: grid;
          grid-template-columns: repeat(auto-fit, minmax(min(100%, 380px), 1fr));
          gap: 16px;
          margin-bottom: 18px;
        "
      >
        <div class="card">
          <div style="display: flex; justify-content: space-between; margin-bottom: 8px">
            <span style="font-weight: 600">Динамика RPS (OK vs Errors)</span>
            <span class="mono" style="color: var(--text-muted); font-size: 11.5px">
              max {{ rpsChart.maxLabel }}
            </span>
          </div>
          <div v-if="!rpsChart.hasData" class="empty-state" style="padding: 24px">
            Недостаточно точек для графика
          </div>
          <template v-else>
            <svg
              viewBox="0 0 560 140"
              preserveAspectRatio="none"
              style="width: 100%; height: 140px; display: block; background: var(--bg); border-radius: 6px"
            >
              <polyline
                fill="none"
                stroke="#10b981"
                stroke-width="2"
                vector-effect="non-scaling-stroke"
                :points="rpsChart.okLine"
              />
              <polyline
                fill="none"
                stroke="#ef4444"
                stroke-width="2"
                vector-effect="non-scaling-stroke"
                :points="rpsChart.errLine"
              />
            </svg>
            <div style="display: flex; justify-content: space-between; font-size: 11.5px; color: var(--text-muted); margin-top: 6px">
              <span>{{ rpsChart.firstTime }}</span>
              <span>
                <span style="color: #10b981">● OK</span> ·
                <span style="color: #ef4444">● Error</span>
              </span>
              <span>{{ rpsChart.lastTime }}</span>
            </div>
          </template>
        </div>

        <div class="card">
          <div style="display: flex; justify-content: space-between; margin-bottom: 8px">
            <span style="font-weight: 600">Задержки: Upstream vs Proxy Overhead</span>
            <span class="mono" style="color: var(--text-muted); font-size: 11.5px">
              max {{ latencyChart.maxLabel }}
            </span>
          </div>
          <div v-if="!latencyChart.hasData" class="empty-state" style="padding: 24px">
            Недостаточно точек для графика
          </div>
          <template v-else>
            <svg
              viewBox="0 0 560 140"
              preserveAspectRatio="none"
              style="width: 100%; height: 140px; display: block; background: var(--bg); border-radius: 6px"
            >
              <polyline
                fill="none"
                stroke="#60a5fa"
                stroke-width="2"
                vector-effect="non-scaling-stroke"
                :points="latencyChart.p95UpLine"
              />
              <polyline
                fill="none"
                stroke="#94a3b8"
                stroke-width="1.5"
                stroke-dasharray="4 3"
                vector-effect="non-scaling-stroke"
                :points="latencyChart.p50UpLine"
              />
              <polyline
                fill="none"
                stroke="#34d399"
                stroke-width="2"
                vector-effect="non-scaling-stroke"
                :points="latencyChart.p95OvLine"
              />
            </svg>
            <div style="display: flex; justify-content: space-between; gap: 10px; font-size: 11.5px; color: var(--text-muted); margin-top: 6px">
              <span>{{ latencyChart.firstTime }}</span>
              <span style="display: inline-flex; gap: 12px; flex-wrap: wrap; justify-content: center">
                <span style="color: #60a5fa">● Upstream p95</span>
                <span style="color: #94a3b8">-- Upstream p50</span>
                <span style="color: #34d399">● Spine Overhead p95</span>
              </span>
              <span>{{ latencyChart.lastTime }}</span>
            </div>
          </template>
        </div>
      </div>

      <!-- Таблица связей -->
      <div v-if="topology.edges.length > 0" class="card">
        <div style="font-weight: 600; margin-bottom: 10px">Детализация связей сервисов</div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>Caller (источник)</th>
                <th>Target (назначение)</th>
                <th>Протокол</th>
                <th>RPS</th>
                <th>Ошибки</th>
                <th>Upstream p50</th>
                <th>Upstream p95</th>
                <th>Upstream p99</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="e in topology.edges"
                :key="`${e.caller}-${e.target}-${e.protocol}`"
                :class="{
                  'row-selected': selectedCaller === e.caller && selectedTarget === e.target,
                }"
                style="cursor: pointer"
                @click="selectEdge(e)"
              >
                <td class="mono" style="font-weight: 600">{{ e.caller }}</td>
                <td class="mono" style="font-weight: 600; color: #60a5fa">{{ e.target }}</td>
                <td>
                  <span :class="['badge', e.protocol === 'grpc' ? 'badge-purple' : 'badge-blue']">
                    {{ e.protocol.toUpperCase() }}
                  </span>
                </td>
                <td class="mono">{{ e.rps.toFixed(2) }} /s</td>
                <td class="mono">
                  <span :class="['badge', e.error_rate > 0.01 ? 'badge-red' : 'badge-green']">
                    {{ (e.error_rate * 100).toFixed(2) }}%
                  </span>
                </td>
                <td class="mono">{{ fmtMs(e.p50_upstream_ms) }}</td>
                <td class="mono">{{ fmtMs(e.p95_upstream_ms) }}</td>
                <td class="mono">{{ fmtMs(e.p99_upstream_ms) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </div>
</template>
