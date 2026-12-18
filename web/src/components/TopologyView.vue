<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue'
import { apiFetch } from '../api'
import {
  ApiError,
  type MonitoringCodeStat,
  type MonitoringEdge,
  type MonitoringMethodStat,
  type MonitoringMethodsRep,
  type MonitoringNode,
  type MonitoringSeriesRep,
  type MonitoringTopologyRep,
  toNum,
} from '../types'

type WindowKey = '5m' | '15m' | '1h' | '24h'
type RateUnit = 'rpm' | 'rps'
type ColorMode = 'health' | 'latency' | 'protocol'
type LabelMode = 'auto' | 'all' | 'none'
type ErrSortMode = 'count' | 'rate'
type NodeDirMode = 'all' | 'in' | 'out'
type MethodSortCol = 'rps' | 'error_rate' | 'p50' | 'p95' | 'p99'
type InspectorTab = 'methods' | 'edges'

const NODE_W = 208
const NODE_H = 64

const windowVal = ref<WindowKey>('1h')
const rateUnit = ref<RateUnit>('rpm')
const colorMode = ref<ColorMode>('health')
const labelMode = ref<LabelMode>('auto')
const flowPaused = ref(false)
const graphExpanded = ref(false)

const loading = ref(false)
const loadError = ref('')

const topology = ref<MonitoringTopologyRep | null>(null)
const globalMethods = ref<MonitoringMethodsRep | null>(null)
const scopedMethods = ref<MonitoringMethodStat[] | null>(null)
const series = ref<MonitoringSeriesRep | null>(null)

// Текущий фокус drill-down
const selectedCaller = ref('')
const selectedTarget = ref('')
const selectedProtocol = ref('')
const selectedNode = ref('')
const selectedNodeDir = ref<NodeDirMode>('all')
const selectedMethod = ref<MonitoringMethodStat | null>(null)

// Hover-состояния для синхронной подсветки графа и топов
const hoveredNode = ref('')
const hoveredEdgeKey = ref('')

// Pan / Zoom и ручное перетаскивание узлов на графе
const zoom = ref(1)
const pan = reactive({ x: 0, y: 0 })
const nodeOffsets = reactive<Record<string, { dx: number; dy: number }>>({})

const svgRef = ref<SVGSVGElement | null>(null)
const graphWrapRef = ref<HTMLDivElement | null>(null)
const inspectorRef = ref<HTMLDivElement | null>(null)

const tooltip = reactive<{
  visible: boolean
  x: number
  y: number
  kind: 'node' | 'edge'
  title: string
  subtitle: string
  protocol: string
  lines: Array<{ label: string; value: string; tone?: string }>
  hint: string
}>({
  visible: false,
  x: 0,
  y: 0,
  kind: 'edge',
  title: '',
  subtitle: '',
  protocol: '',
  lines: [],
  hint: '',
})

// Сортировки и фильтры инспектора и топов
const errSortMode = ref<ErrSortMode>('count')
const inspectorTab = ref<InspectorTab>('methods')
const methodSearch = ref('')
const methodSortCol = ref<MethodSortCol>('rps')
const methodSortAsc = ref(false)

// Индексы наведения на графиках временных рядов
const rpsHoverIdx = ref<number | null>(null)
const latHoverIdx = ref<number | null>(null)

let timer: ReturnType<typeof setInterval> | null = null

function edgeKeyOf(caller: string, target: string, protocol: string): string {
  return `${caller}\0${target}\0${protocol}`
}

function pairKeyOf(caller: string, target: string): string {
  return `${caller}\0${target}`
}

function methodKeyOf(m: MonitoringMethodStat): string {
  return `${m.caller}\0${m.target}\0${m.protocol}\0${m.method}`
}

function readUrlState() {
  const sp = new URLSearchParams(window.location.search)
  const w = sp.get('window')
  if (w === '5m' || w === '15m' || w === '1h' || w === '24h') {
    windowVal.value = w
  }
  const u = sp.get('unit')
  if (u === 'rpm' || u === 'rps') {
    rateUnit.value = u
  }
  const c = sp.get('caller') || ''
  const t = sp.get('target') || ''
  const p = sp.get('protocol') || ''
  const n = sp.get('node') || ''
  const m = sp.get('method') || ''

  if (c && t) {
    selectedCaller.value = c
    selectedTarget.value = t
    selectedProtocol.value = p
    if (m) {
      selectedMethod.value = {
        caller: c,
        target: t,
        protocol: p,
        method: m,
        rps: 0,
        error_rps: 0,
        error_rate: 0,
        p50_upstream_ms: 0,
        p95_upstream_ms: 0,
        p99_upstream_ms: 0,
      }
    }
  } else if (n) {
    selectedNode.value = n
  }
}

function syncUrlState() {
  if (!window.location.pathname.startsWith('/topology')) return
  const sp = new URLSearchParams()
  if (windowVal.value !== '1h') sp.set('window', windowVal.value)
  if (rateUnit.value !== 'rpm') sp.set('unit', rateUnit.value)
  if (selectedCaller.value && selectedTarget.value) {
    sp.set('caller', selectedCaller.value)
    sp.set('target', selectedTarget.value)
    if (selectedProtocol.value) sp.set('protocol', selectedProtocol.value)
    if (selectedMethod.value) sp.set('method', selectedMethod.value.method)
  } else if (selectedNode.value) {
    sp.set('node', selectedNode.value)
  }
  const qs = sp.toString()
  const nextUrl = qs ? `/topology?${qs}` : '/topology'
  if (window.location.pathname + window.location.search !== nextUrl) {
    window.history.replaceState({}, '', nextUrl)
  }
}

function resolveSeriesParams(): URLSearchParams {
  const sp = new URLSearchParams({ window: windowVal.value })
  if (selectedMethod.value) {
    sp.set('caller', selectedMethod.value.caller)
    sp.set('target', selectedMethod.value.target)
    if (selectedMethod.value.protocol) sp.set('protocol', selectedMethod.value.protocol)
    sp.set('method', selectedMethod.value.method)
    return sp
  }
  if (selectedCaller.value && selectedTarget.value) {
    sp.set('caller', selectedCaller.value)
    sp.set('target', selectedTarget.value)
    if (selectedProtocol.value) sp.set('protocol', selectedProtocol.value)
    return sp
  }
  if (selectedNode.value) {
    const edges = topology.value?.edges || []
    const hasIn = edges.some((e) => e.target === selectedNode.value)
    const hasOut = edges.some((e) => e.caller === selectedNode.value)
    if (selectedNodeDir.value === 'out' || (!hasIn && hasOut)) {
      sp.set('caller', selectedNode.value)
    } else {
      sp.set('target', selectedNode.value)
    }
  }
  return sp
}

async function loadSeriesOnly() {
  if (!topology.value?.prometheus_configured || !topology.value?.prometheus_available) {
    series.value = null
    return
  }
  try {
    const sp = resolveSeriesParams()
    series.value = await apiFetch<MonitoringSeriesRep>(`/monitoring/series?${sp.toString()}`)
  } catch {
    // сохраняем предыдущий график при одиночном сетевом сбое
  }
}

async function loadScopedMethodsIfNeeded() {
  if (!topology.value?.prometheus_configured || !topology.value?.prometheus_available) {
    scopedMethods.value = null
    return
  }
  if (!selectedCaller.value || !selectedTarget.value) {
    scopedMethods.value = null
    return
  }
  try {
    const sp = new URLSearchParams({
      window: windowVal.value,
      caller: selectedCaller.value,
      target: selectedTarget.value,
    })
    if (selectedProtocol.value) sp.set('protocol', selectedProtocol.value)
    const rep = await apiFetch<MonitoringMethodsRep>(`/monitoring/method?${sp.toString()}`)
    scopedMethods.value = rep.methods || []
    if (selectedMethod.value) {
      const refreshed = (rep.methods || []).find(
        (m) =>
          m.method === selectedMethod.value?.method &&
          (!selectedMethod.value?.protocol || m.protocol === selectedMethod.value.protocol),
      )
      if (refreshed) selectedMethod.value = refreshed
    }
  } catch {
    scopedMethods.value = null
  }
}

async function loadAll() {
  loading.value = true
  try {
    const topo = await apiFetch<MonitoringTopologyRep>(
      `/monitoring/topology?window=${windowVal.value}`,
    )
    topology.value = topo
    loadError.value = ''

    if (topo.prometheus_configured && topo.prometheus_available) {
      const seriesSp = resolveSeriesParams()
      const [mRep, sRep] = await Promise.all([
        apiFetch<MonitoringMethodsRep>(`/monitoring/method?window=${windowVal.value}`),
        apiFetch<MonitoringSeriesRep>(`/monitoring/series?${seriesSp.toString()}`),
      ])
      globalMethods.value = mRep
      series.value = sRep

      if (selectedMethod.value && mRep.methods) {
        const match = mRep.methods.find(
          (m) =>
            m.caller === selectedMethod.value?.caller &&
            m.target === selectedMethod.value?.target &&
            m.method === selectedMethod.value?.method &&
            (!selectedMethod.value?.protocol || m.protocol === selectedMethod.value.protocol),
        )
        if (match) selectedMethod.value = match
      }

      if (selectedCaller.value && selectedTarget.value) {
        await loadScopedMethodsIfNeeded()
      } else {
        scopedMethods.value = null
      }
    } else {
      globalMethods.value = null
      scopedMethods.value = null
      series.value = null
    }
  } catch (err) {
    loadError.value =
      err instanceof ApiError ? err.message : 'Не удалось загрузить данные мониторинга'
  } finally {
    loading.value = false
  }
}

function setWindow(w: WindowKey) {
  windowVal.value = w
  syncUrlState()
  void loadAll()
}

function setUnit(u: RateUnit) {
  rateUnit.value = u
  syncUrlState()
}

function scrollToInspector() {
  void nextTick(() => {
    inspectorRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
  })
}

function selectEdge(edge: MonitoringEdge, scroll = false) {
  const isSame =
    selectedCaller.value === edge.caller &&
    selectedTarget.value === edge.target &&
    selectedProtocol.value === edge.protocol &&
    !selectedMethod.value
  if (isSame) {
    clearSelection()
    return
  }
  selectedNode.value = ''
  selectedCaller.value = edge.caller
  selectedTarget.value = edge.target
  selectedProtocol.value = edge.protocol
  selectedMethod.value = null
  inspectorTab.value = 'methods'
  syncUrlState()
  void Promise.all([loadScopedMethodsIfNeeded(), loadSeriesOnly()])
  if (scroll) scrollToInspector()
}

function selectNode(nodeName: string, scroll = false) {
  if (selectedNode.value === nodeName && !selectedMethod.value) {
    clearSelection()
    return
  }
  selectedCaller.value = ''
  selectedTarget.value = ''
  selectedProtocol.value = ''
  selectedMethod.value = null
  scopedMethods.value = null
  selectedNode.value = nodeName
  selectedNodeDir.value = 'all'
  inspectorTab.value = 'methods'
  syncUrlState()
  void loadSeriesOnly()
  if (scroll) scrollToInspector()
}

function selectMethodRow(m: MonitoringMethodStat, fromLeaderboard = false) {
  const cur = selectedMethod.value
  if (
    !fromLeaderboard &&
    cur &&
    cur.caller === m.caller &&
    cur.target === m.target &&
    cur.protocol === m.protocol &&
    cur.method === m.method
  ) {
    selectedMethod.value = null
    syncUrlState()
    void loadSeriesOnly()
    return
  }

  if (fromLeaderboard || (!selectedCaller.value && !selectedNode.value)) {
    selectedNode.value = ''
    selectedCaller.value = m.caller
    selectedTarget.value = m.target
    selectedProtocol.value = m.protocol
    void loadScopedMethodsIfNeeded()
  }
  selectedMethod.value = m
  inspectorTab.value = 'methods'
  syncUrlState()
  void loadSeriesOnly()
  if (fromLeaderboard) scrollToInspector()
}

function clearMethodFocus() {
  selectedMethod.value = null
  syncUrlState()
  void loadSeriesOnly()
}

function clearSelection() {
  selectedCaller.value = ''
  selectedTarget.value = ''
  selectedProtocol.value = ''
  selectedNode.value = ''
  selectedMethod.value = null
  scopedMethods.value = null
  syncUrlState()
  void loadSeriesOnly()
}

// ── Форматирование единиц ───────────────────────────────

function fmtRate(rps: number | undefined, compact = false): string {
  const val = rps || 0
  const suffix = rateUnit.value === 'rpm' ? (compact ? 'rpm' : 'req/m') : compact ? 'rps' : 'req/s'
  if (val <= 0) return `0 ${suffix}`

  if (rateUnit.value === 'rpm') {
    const rpm = val * 60
    if (rpm >= 1000) return `${(rpm / 1000).toFixed(1)}k ${suffix}`
    if (rpm >= 100) return `${Math.round(rpm)} ${suffix}`
    if (rpm >= 10) return `${rpm.toFixed(1)} ${suffix}`
    if (rpm >= 0.1) return `${rpm.toFixed(2)} ${suffix}`
    if (rpm >= 0.01) return `${rpm.toFixed(2)} ${suffix}`
    return `<0.01 ${suffix}`
  }

  if (val >= 100) return `${val.toFixed(1)} ${suffix}`
  if (val >= 1) return `${val.toFixed(2)} ${suffix}`
  if (val >= 0.01) return `${val.toFixed(3)} ${suffix}`
  return `${val.toFixed(4)} ${suffix}`
}

function fmtBothRates(rps: number): string {
  const rpm = rps * 60
  const rpmStr = rpm >= 10 ? `${rpm.toFixed(1)} rpm` : `${rpm.toFixed(2)} rpm`
  const rpsStr = rps >= 1 ? `${rps.toFixed(2)} rps` : `${rps.toFixed(4)} rps`
  return `${rpmStr} (${rpsStr})`
}

function fmtMs(v: number | undefined, compact = false): string {
  if (!v || v <= 0) return '—'
  if (v >= 1000) return `${(v / 1000).toFixed(compact ? 1 : 2)} s`
  if (v >= 100) return `${Math.round(v)} ms`
  if (v >= 1) return `${v.toFixed(compact ? 1 : 2)} ms`
  return `${v.toFixed(3)} ms`
}

function fmtZeroMs(v: number | undefined): string {
  if (!v || v <= 0) return '0.00 ms'
  if (v >= 1000) return `${(v / 1000).toFixed(2)} s`
  return v < 1 ? `${v.toFixed(3)} ms` : `${v.toFixed(2)} ms`
}

function truncateText(s: string, maxLen: number): string {
  return s.length > maxLen ? `${s.slice(0, maxLen - 1)}…` : s
}

function formatTs(unixSec: number): string {
  if (!unixSec) return ''
  const d = new Date(unixSec * 1000)
  return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

// ── Цветовая семантика ──────────────────────────────────

function latencyColor(p95Ms: number): string {
  if (p95Ms >= 1000) return '#ef4444'
  if (p95Ms >= 250) return '#f59e0b'
  return '#10b981'
}

function resolveEdgeColor(e: MonitoringEdge): string {
  if (colorMode.value === 'protocol') {
    return e.protocol === 'grpc' ? '#8b5cf6' : '#3b82f6'
  }
  if (colorMode.value === 'latency') {
    return latencyColor(e.p95_upstream_ms)
  }
  if (e.error_rate >= 0.05) return '#ef4444'
  if (e.error_rate >= 0.01 || e.p95_upstream_ms >= 1000) return '#f59e0b'
  return e.protocol === 'grpc' ? '#8b5cf6' : '#3b82f6'
}

// ── Слоистая DAG-раскладка (Sugiyama + Barycenter) ──────

interface DagNodeView {
  name: string
  shortName: string
  title: string
  badge: string
  badgeTone: 'k8s' | 'ext' | 'caller'
  layer: number
  x: number
  y: number
  inRps: number
  outRps: number
  errRate: number
  p95Ms: number
  inCount: number
  outCount: number
  statusColor: string
  critical: boolean
  subText: string
  errText: string
}

interface DagEdgeView {
  key: string
  pairKey: string
  edge: MonitoringEdge
  path: string
  labelX: number
  labelY: number
  labelW: number
  labelText: string
  showLabel: boolean
  strokeW: number
  color: string
  flowDur: string
  isBackEdge: boolean
  targetDotX: number
  targetDotY: number
}

const dagLayout = computed(() => {
  const edges = topology.value?.edges || []
  if (edges.length === 0) {
    return {
      width: 960,
      height: 280,
      layerHeaders: [] as Array<{ x: number; label: string }>,
      nodes: [] as DagNodeView[],
      links: [] as DagEdgeView[],
    }
  }

  const metaByName = new Map<string, MonitoringNode>()
  for (const n of topology.value?.nodes || []) {
    metaByName.set(n.name, n)
  }

  interface NodeAcc {
    name: string
    inRps: number
    outRps: number
    inErrRps: number
    outErrRps: number
    maxInP95: number
    maxOutP95: number
    inCount: number
    outCount: number
  }

  const accMap = new Map<string, NodeAcc>()
  const ensureAcc = (name: string): NodeAcc => {
    let a = accMap.get(name)
    if (!a) {
      a = {
        name,
        inRps: 0,
        outRps: 0,
        inErrRps: 0,
        outErrRps: 0,
        maxInP95: 0,
        maxOutP95: 0,
        inCount: 0,
        outCount: 0,
      }
      accMap.set(name, a)
    }
    return a
  }

  for (const e of edges) {
    const src = ensureAcc(e.caller)
    const dst = ensureAcc(e.target)
    src.outRps += e.rps
    src.outErrRps += e.error_rps
    src.maxOutP95 = Math.max(src.maxOutP95, e.p95_upstream_ms)
    src.outCount += 1

    dst.inRps += e.rps
    dst.inErrRps += e.error_rps
    dst.maxInP95 = Math.max(dst.maxInP95, e.p95_upstream_ms)
    dst.inCount += 1
  }

  const allNames = Array.from(accMap.keys())

  // Сортируем кандидатов для ациклической ориентации (источники раньше стоков)
  const orderedForDag = [...allNames].sort((a, b) => {
    const na = accMap.get(a)!
    const nb = accMap.get(b)!
    const scoreA = (na.inCount === 0 ? 1000 : 0) + (na.outRps - na.inRps)
    const scoreB = (nb.inCount === 0 ? 1000 : 0) + (nb.outRps - nb.inRps)
    return scoreB - scoreA || a.localeCompare(b)
  })

  // Строим DAG без циклов (greedy cycle removal)
  const forwardAdj = new Map<string, Set<string>>()
  for (const name of allNames) forwardAdj.set(name, new Set())

  const canReach = (from: string, goal: string): boolean => {
    if (from === goal) return true
    const visited = new Set<string>([from])
    const queue = [from]
    while (queue.length > 0) {
      const cur = queue.shift()!
      for (const nxt of forwardAdj.get(cur) || []) {
        if (nxt === goal) return true
        if (!visited.has(nxt)) {
          visited.add(nxt)
          queue.push(nxt)
        }
      }
    }
    return false
  }

  const sortedEdgesForDag = [...edges].sort((a, b) => {
    const rankDiffA = orderedForDag.indexOf(b.target) - orderedForDag.indexOf(a.target)
    return b.rps - a.rps || rankDiffA
  })

  const backEdgePairs = new Set<string>()
  for (const e of sortedEdgesForDag) {
    if (e.caller === e.target) {
      backEdgePairs.add(pairKeyOf(e.caller, e.target))
      continue
    }
    if (canReach(e.target, e.caller)) {
      backEdgePairs.add(pairKeyOf(e.caller, e.target))
    } else {
      forwardAdj.get(e.caller)!.add(e.target)
    }
  }

  // Вычисляем расстояние до стока (sink-tightening: короткие связи прижимаются к своим таргетам)
  const distMemo = new Map<string, number>()
  const calcDistToSink = (u: string): number => {
    const cached = distMemo.get(u)
    if (cached !== undefined) return cached
    const outs = forwardAdj.get(u)
    if (!outs || outs.size === 0) {
      distMemo.set(u, 0)
      return 0
    }
    let best = 0
    for (const v of outs) {
      best = Math.max(best, calcDistToSink(v) + 1)
    }
    distMemo.set(u, best)
    return best
  }

  let maxLayer = 0
  for (const name of allNames) {
    maxLayer = Math.max(maxLayer, calcDistToSink(name))
  }
  if (maxLayer === 0 && allNames.length > 1) {
    maxLayer = 1
  }

  const layerByNode = new Map<string, number>()
  const columns: string[][] = Array.from({ length: maxLayer + 1 }, () => [])
  for (const name of allNames) {
    const d = distMemo.get(name) || 0
    const layer = Math.max(0, maxLayer - d)
    layerByNode.set(name, layer)
    columns[layer]!.push(name)
  }

  // Начальный порядок внутри каждой колонки — по суммарному потоку
  for (const col of columns) {
    col.sort((a, b) => {
      const na = accMap.get(a)!
      const nb = accMap.get(b)!
      return nb.inRps + nb.outRps - (na.inRps + na.outRps) || a.localeCompare(b)
    })
  }

  // Барицентрическая сортировка для минимизации пересечений дуг
  const posInCol = new Map<string, number>()
  const refreshPos = () => {
    for (const col of columns) {
      const denom = Math.max(col.length - 1, 1)
      col.forEach((name, idx) => {
        posInCol.set(name, col.length === 1 ? 0.5 : idx / denom)
      })
    }
  }
  refreshPos()

  for (let sweep = 0; sweep < 6; sweep++) {
    const leftToRight = sweep % 2 === 0
    const startL = leftToRight ? 1 : maxLayer - 1
    const endL = leftToRight ? maxLayer : 0
    const stepL = leftToRight ? 1 : -1

    for (let l = startL; leftToRight ? l <= endL : l >= endL; l += stepL) {
      const col = columns[l]!
      const bary = new Map<string, number>()
      col.forEach((name, idx) => {
        let weightedSum = 0
        let weightTotal = 0
        for (const e of edges) {
          let neighbor = ''
          if (e.target === name && layerByNode.get(e.caller) !== l) {
            neighbor = e.caller
          } else if (e.caller === name && layerByNode.get(e.target) !== l) {
            neighbor = e.target
          }
          if (neighbor) {
            const distLayers = Math.max(1, Math.abs((layerByNode.get(neighbor) || 0) - l))
            const w = (1 + Math.log1p(e.rps * 60)) / distLayers
            weightedSum += (posInCol.get(neighbor) ?? 0.5) * w
            weightTotal += w
          }
        }
        bary.set(name, weightTotal > 0 ? weightedSum / weightTotal : idx / Math.max(col.length, 1))
      })
      col.sort((a, b) => (bary.get(a) || 0) - (bary.get(b) || 0) || a.localeCompare(b))
      refreshPos()
    }
  }

  // Геометрия холста
  const numCols = columns.length
  const maxRows = Math.max(...columns.map((c) => c.length), 1)
  const colGap = numCols <= 2 ? 250 : numCols === 3 ? 175 : 145
  const padX = 34
  const headerH = 38
  const rowGap = maxRows > 8 ? 16 : 22
  const colStepY = NODE_H + rowGap

  const width = Math.max(820, padX * 2 + numCols * NODE_W + Math.max(0, numCols - 1) * colGap)
  const bodyH = Math.max(220, maxRows * colStepY + 24)
  const height = headerH + bodyH

  // Заголовки слоёв
  const layerHeaders = columns.map((_, idx) => {
    const cx = padX + idx * (NODE_W + colGap) + NODE_W / 2
    let label = `СЛОЙ ${idx + 1}`
    if (numCols === 1) label = 'СЕРВИСЫ'
    else if (idx === 0) label = numCols === 2 ? 'CALLERS (ИСТОЧНИКИ)' : 'ИНИЦИАТОРЫ ЦЕПОЧЕК'
    else if (idx === numCols - 1) label = 'ЦЕЛЕВЫЕ СЕРВИСЫ'
    else label = numCols === 3 ? 'ПРОМЕЖУТОЧНЫЕ СЕРВИСЫ' : `ПРОМЕЖУТОЧНЫЙ СЛОЙ ${idx}`
    return { x: cx, label }
  })

  // Координаты карточек сервисов (с учётом ручного drag-смещения)
  const nodeViews: DagNodeView[] = []
  const nodeByName = new Map<string, DagNodeView>()

  columns.forEach((col, colIdx) => {
    const colTotalH = col.length * NODE_H + Math.max(0, col.length - 1) * rowGap
    const startY = headerH + (bodyH - colTotalH) / 2
    const baseX = padX + colIdx * (NODE_W + colGap)

    col.forEach((name, rowIdx) => {
      const acc = accMap.get(name)!
      const meta = metaByName.get(name)
      const off = nodeOffsets[name]
      const x = baseX + (off?.dx || 0)
      const y = startY + rowIdx * colStepY + (off?.dy || 0)

      const isPureCaller = acc.inCount === 0
      const primaryRps = isPureCaller ? acc.outRps : acc.inRps
      const primaryErr = isPureCaller ? acc.outErrRps : acc.inErrRps
      const errRate = primaryRps > 0 ? Math.min(primaryErr / primaryRps, 1) : 0
      const p95Ms = isPureCaller ? acc.maxOutP95 : acc.maxInP95

      let statusColor = '#10b981'
      let critical = false
      if (errRate >= 0.05) {
        statusColor = '#ef4444'
        critical = !isPureCaller
      } else if (errRate >= 0.01 || (!isPureCaller && p95Ms >= 1000)) {
        statusColor = '#f59e0b'
      } else if (isPureCaller) {
        statusColor = '#3b82f6'
      }

      let badge = 'SRC'
      let badgeTone: 'k8s' | 'ext' | 'caller' = 'caller'
      if (meta?.registered) {
        if (meta.kind === 'external') {
          badge = 'EXT'
          badgeTone = 'ext'
        } else {
          badge = 'K8S'
          badgeTone = 'k8s'
        }
      } else if (!isPureCaller) {
        badge = 'SVC'
        badgeTone = 'k8s'
      }

      const subText = isPureCaller
        ? `out ${fmtRate(primaryRps, true)}`
        : `${fmtRate(primaryRps, true)} · ${fmtMs(p95Ms, true)}`
      const errText = errRate >= 0.001 ? `${(errRate * 100).toFixed(errRate >= 0.1 ? 0 : 1)}%` : ''

      const view: DagNodeView = {
        name,
        shortName: truncateText(name, 19),
        title: meta?.title || name,
        badge,
        badgeTone,
        layer: colIdx,
        x,
        y,
        inRps: acc.inRps,
        outRps: acc.outRps,
        errRate,
        p95Ms,
        inCount: acc.inCount,
        outCount: acc.outCount,
        statusColor,
        critical,
        subText,
        errText,
      }
      nodeViews.push(view)
      nodeByName.set(name, view)
    })
  })

  // Распределение портов подключения дуг по правой и левой граням карточек
  const outByNode = new Map<string, MonitoringEdge[]>()
  const inByNode = new Map<string, MonitoringEdge[]>()
  for (const e of edges) {
    if (!outByNode.has(e.caller)) outByNode.set(e.caller, [])
    if (!inByNode.has(e.target)) inByNode.set(e.target, [])
    outByNode.get(e.caller)!.push(e)
    inByNode.get(e.target)!.push(e)
  }

  const outPortOffset = new Map<string, number>()
  for (const list of outByNode.values()) {
    list.sort((a, b) => {
      const ya = nodeByName.get(a.target)?.y || 0
      const yb = nodeByName.get(b.target)?.y || 0
      return ya - yb || a.protocol.localeCompare(b.protocol)
    })
    const span = Math.min(NODE_H - 22, (list.length - 1) * 7)
    list.forEach((e, i) => {
      const off = list.length <= 1 ? 0 : -span / 2 + (i / (list.length - 1)) * span
      outPortOffset.set(edgeKeyOf(e.caller, e.target, e.protocol), off)
    })
  }

  const inPortOffset = new Map<string, number>()
  for (const list of inByNode.values()) {
    list.sort((a, b) => {
      const ya = nodeByName.get(a.caller)?.y || 0
      const yb = nodeByName.get(b.caller)?.y || 0
      return ya - yb || a.protocol.localeCompare(b.protocol)
    })
    const span = Math.min(NODE_H - 22, (list.length - 1) * 7)
    list.forEach((e, i) => {
      const off = list.length <= 1 ? 0 : -span / 2 + (i / (list.length - 1)) * span
      inPortOffset.set(edgeKeyOf(e.caller, e.target, e.protocol), off)
    })
  }

  // Считаем кратные рёбра между одной парой
  const pairCounts = new Map<string, number>()
  for (const e of edges) {
    const pk = pairKeyOf(e.caller, e.target)
    pairCounts.set(pk, (pairCounts.get(pk) || 0) + 1)
  }
  const pairIdxSeen = new Map<string, number>()

  const maxRps = Math.max(...edges.map((e) => e.rps), 0.0001)
  const logMax = Math.log1p(maxRps * 3600)

  // Порог авто-показа подписей при плотном графе
  const rpsSorted = [...edges].map((e) => e.rps).sort((a, b) => b - a)
  const autoRpsCutoff = edges.length > 16 ? (rpsSorted[11] ?? 0) : 0

  const links: DagEdgeView[] = edges.map((e) => {
    const ek = edgeKeyOf(e.caller, e.target, e.protocol)
    const pk = pairKeyOf(e.caller, e.target)
    const countInPair = pairCounts.get(pk) || 1
    const idxInPair = pairIdxSeen.get(pk) || 0
    pairIdxSeen.set(pk, idxInPair + 1)

    const src = nodeByName.get(e.caller)!
    const dst = nodeByName.get(e.target)!

    const y1 = src.y + NODE_H / 2 + (outPortOffset.get(ek) || 0)
    const y2 = dst.y + NODE_H / 2 + (inPortOffset.get(ek) || 0)
    const isBack = backEdgePairs.has(pk) || src.x >= dst.x

    let path = ''
    let cx1 = 0
    let cy1 = 0
    let cx2 = 0
    let cy2 = 0
    let x1 = src.x + NODE_W
    let x2 = dst.x

    const multiBend = countInPair > 1 ? (idxInPair - (countInPair - 1) / 2) * 26 : 0

    if (e.caller === e.target) {
      x1 = src.x + NODE_W - 24
      x2 = src.x + 24
      const loopY = src.y - 42
      cx1 = x1 + 30
      cy1 = loopY
      cx2 = x2 - 30
      cy2 = loopY
      path = `M ${x1} ${src.y} C ${cx1} ${cy1}, ${cx2} ${cy2}, ${x2} ${src.y}`
    } else if (isBack) {
      // Обратная дуга цикла — плавно огибает снизу
      x1 = src.x + NODE_W / 2
      x2 = dst.x + NODE_W / 2
      const bottomArc = Math.max(src.y, dst.y) + NODE_H + 54 + Math.abs(multiBend)
      cx1 = x1
      cy1 = bottomArc
      cx2 = x2
      cy2 = bottomArc
      path = `M ${x1} ${src.y + NODE_H} C ${cx1} ${cy1}, ${cx2} ${cy2}, ${x2} ${dst.y + NODE_H}`
    } else {
      const dx = Math.max((x2 - x1) * 0.48, 58)
      const layerJump = Math.abs(dst.layer - src.layer)
      // Длинные дуги через промежуточную колонку слегка изгибаем дугой, чтобы не резать карточки посередине
      const jumpArc = layerJump >= 2 ? (y1 <= height / 2 ? -34 : 34) : 0
      cx1 = x1 + dx
      cy1 = y1 + multiBend + jumpArc
      cx2 = x2 - dx
      cy2 = y2 + multiBend + jumpArc
      path = `M ${x1} ${y1} C ${cx1} ${cy1}, ${cx2} ${cy2}, ${x2} ${y2}`
    }

    let t = 0.5
    if (countInPair > 1) {
      t = idxInPair % 2 === 0 ? 0.42 : 0.58
    } else if (Math.abs(y2 - y1) > 80) {
      t = y1 < y2 ? 0.44 : 0.56
    }
    const mt = 1 - t
    const startY = e.caller === e.target ? src.y : isBack ? src.y + NODE_H : y1
    const endY = e.caller === e.target ? src.y : isBack ? dst.y + NODE_H : y2
    const labelX =
      mt * mt * mt * x1 + 3 * mt * mt * t * cx1 + 3 * mt * t * t * cx2 + t * t * t * x2
    const labelY =
      mt * mt * mt * startY + 3 * mt * mt * t * cy1 + 3 * mt * t * t * cy2 + t * t * t * endY

    const normWeight = logMax > 0 ? Math.log1p(e.rps * 3600) / logMax : 0.3
    const strokeW = Number((1.7 + normWeight * 3.8).toFixed(2))
    const flowDur = `${Math.max(0.75, 2.7 - normWeight * 1.75).toFixed(2)}s`

    const latPart = e.p95_upstream_ms > 0 ? ` · ${fmtMs(e.p95_upstream_ms, true)}` : ''
    const labelText = `${fmtRate(e.rps, true)}${latPart}`
    const labelW = Math.max(Math.round(labelText.length * 6.5 + 18), 78)

    const important = e.error_rate >= 0.01 || e.rps >= autoRpsCutoff
    const showLabel =
      labelMode.value === 'all' ? true : labelMode.value === 'none' ? false : important

    return {
      key: ek,
      pairKey: pk,
      edge: e,
      path,
      labelX,
      labelY,
      labelW,
      labelText,
      showLabel,
      strokeW,
      color: resolveEdgeColor(e),
      flowDur,
      isBackEdge: isBack,
      targetDotX: isBack ? x2 : x2 - 2.5,
      targetDotY: isBack ? dst.y + NODE_H : y2,
    }
  })

  // Анти-коллизия капсул подписей на дугах
  for (let pass = 0; pass < 4; pass++) {
    for (let i = 0; i < links.length; i++) {
      const a = links[i]!
      if (!a.showLabel) continue
      for (let j = i + 1; j < links.length; j++) {
        const b = links[j]!
        if (!b.showLabel) continue
        if (Math.abs(a.labelX - b.labelX) < (a.labelW + b.labelW) / 2 + 6) {
          const dy = b.labelY - a.labelY
          if (Math.abs(dy) < 23) {
            const shift = (23 - Math.abs(dy)) / 2
            const dir = dy >= 0 ? 1 : -1
            a.labelY = Math.max(headerH + 12, Math.min(height - 14, a.labelY - dir * shift))
            b.labelY = Math.max(headerH + 12, Math.min(height - 14, b.labelY + dir * shift))
          }
        }
      }
    }
  }

  return {
    width,
    height,
    layerHeaders,
    nodes: nodeViews,
    links,
  }
})

// Подсветка и фокус элементов на графе
function isLinkFocused(lnk: DagEdgeView): boolean {
  if (hoveredEdgeKey.value) {
    return lnk.key === hoveredEdgeKey.value || lnk.pairKey === hoveredEdgeKey.value
  }
  if (hoveredNode.value) {
    return lnk.edge.caller === hoveredNode.value || lnk.edge.target === hoveredNode.value
  }
  if (selectedCaller.value && selectedTarget.value) {
    return (
      lnk.edge.caller === selectedCaller.value &&
      lnk.edge.target === selectedTarget.value &&
      (!selectedProtocol.value || lnk.edge.protocol === selectedProtocol.value)
    )
  }
  if (selectedNode.value) {
    return lnk.edge.caller === selectedNode.value || lnk.edge.target === selectedNode.value
  }
  return true
}

function isLinkSelected(lnk: DagEdgeView): boolean {
  return (
    Boolean(selectedCaller.value && selectedTarget.value) &&
    lnk.edge.caller === selectedCaller.value &&
    lnk.edge.target === selectedTarget.value &&
    (!selectedProtocol.value || lnk.edge.protocol === selectedProtocol.value)
  )
}

function isNodeFocused(nodeName: string): boolean {
  const edges = topology.value?.edges || []
  if (hoveredEdgeKey.value) {
    return edges.some(
      (e) =>
        (edgeKeyOf(e.caller, e.target, e.protocol) === hoveredEdgeKey.value ||
          pairKeyOf(e.caller, e.target) === hoveredEdgeKey.value) &&
        (e.caller === nodeName || e.target === nodeName),
    )
  }
  if (hoveredNode.value) {
    if (hoveredNode.value === nodeName) return true
    return edges.some(
      (e) =>
        (e.caller === hoveredNode.value && e.target === nodeName) ||
        (e.target === hoveredNode.value && e.caller === nodeName),
    )
  }
  if (selectedCaller.value && selectedTarget.value) {
    return nodeName === selectedCaller.value || nodeName === selectedTarget.value
  }
  if (selectedNode.value) {
    if (selectedNode.value === nodeName) return true
    return edges.some(
      (e) =>
        (e.caller === selectedNode.value && e.target === nodeName) ||
        (e.target === selectedNode.value && e.caller === nodeName),
    )
  }
  return true
}

const orderedLinks = computed(() => {
  return [...dagLayout.value.links].sort((a, b) => {
    const scoreA = (isLinkSelected(a) ? 4 : 0) + (isLinkFocused(a) ? 2 : 0)
    const scoreB = (isLinkSelected(b) ? 4 : 0) + (isLinkFocused(b) ? 2 : 0)
    return scoreA - scoreB
  })
})

// ── Интерактив графа: Pan, Zoom, Drag узлов и Тултипы ───

let dragState:
  | {
      mode: 'pan'
      startX: number
      startY: number
      origPanX: number
      origPanY: number
    }
  | {
      mode: 'node'
      nodeName: string
      startX: number
      startY: number
      origDx: number
      origDy: number
      moved: boolean
      scaleRatio: number
    }
  | null = null

function clientToSvgScale(): number {
  const svg = svgRef.value
  if (!svg) return 1
  const rect = svg.getBoundingClientRect()
  if (!rect.width) return 1
  return dagLayout.value.width / rect.width / zoom.value
}

function onCanvasMouseDown(ev: MouseEvent) {
  if (ev.button !== 0) return
  dragState = {
    mode: 'pan',
    startX: ev.clientX,
    startY: ev.clientY,
    origPanX: pan.x,
    origPanY: pan.y,
  }
}

function onNodeMouseDown(ev: MouseEvent, node: DagNodeView) {
  if (ev.button !== 0) return
  ev.stopPropagation()
  const cur = nodeOffsets[node.name] || { dx: 0, dy: 0 }
  dragState = {
    mode: 'node',
    nodeName: node.name,
    startX: ev.clientX,
    startY: ev.clientY,
    origDx: cur.dx,
    origDy: cur.dy,
    moved: false,
    scaleRatio: clientToSvgScale(),
  }
}

function onWindowMouseMove(ev: MouseEvent) {
  if (!dragState) return
  const dxPx = ev.clientX - dragState.startX
  const dyPx = ev.clientY - dragState.startY

  if (dragState.mode === 'pan') {
    const ratio = clientToSvgScale() * zoom.value
    pan.x = dragState.origPanX + dxPx * ratio
    pan.y = dragState.origPanY + dyPx * ratio
    return
  }

  if (Math.hypot(dxPx, dyPx) > 4) {
    dragState.moved = true
    tooltip.visible = false
  }
  if (dragState.moved) {
    nodeOffsets[dragState.nodeName] = {
      dx: dragState.origDx + dxPx * dragState.scaleRatio,
      dy: dragState.origDy + dyPx * dragState.scaleRatio,
    }
  }
}

function onWindowMouseUp() {
  if (dragState && dragState.mode === 'node' && !dragState.moved) {
    selectNode(dragState.nodeName, false)
  }
  dragState = null
}

function onGraphWheel(ev: WheelEvent) {
  if (!ev.ctrlKey && !ev.metaKey && !graphExpanded.value) return
  ev.preventDefault()
  const delta = ev.deltaY < 0 ? 1.12 : 0.89
  zoom.value = Math.min(2.4, Math.max(0.55, Number((zoom.value * delta).toFixed(2))))
}

function adjustZoom(factor: number) {
  zoom.value = Math.min(2.4, Math.max(0.55, Number((zoom.value * factor).toFixed(2))))
}

function resetGraphView() {
  zoom.value = 1
  pan.x = 0
  pan.y = 0
  for (const k of Object.keys(nodeOffsets)) {
    delete nodeOffsets[k]
  }
}

function updateTooltipPos(ev: MouseEvent) {
  const wrap = graphWrapRef.value
  if (!wrap) return
  const rect = wrap.getBoundingClientRect()
  const relX = ev.clientX - rect.left
  const relY = ev.clientY - rect.top
  tooltip.x = Math.min(Math.max(relX + 14, 12), Math.max(rect.width - 270, 12))
  tooltip.y = Math.max(relY - 12, 12)
}

function onEdgeEnter(ev: MouseEvent, lnk: DagEdgeView) {
  hoveredEdgeKey.value = lnk.key
  const e = lnk.edge
  tooltip.kind = 'edge'
  tooltip.title = `${e.caller} → ${e.target}`
  tooltip.subtitle = ''
  tooltip.protocol = e.protocol.toUpperCase()
  tooltip.lines = [
    { label: 'Поток', value: fmtBothRates(e.rps) },
    {
      label: 'Ошибки',
      value: `${(e.error_rate * 100).toFixed(2)}% (${fmtRate(e.error_rps, true)})`,
      tone: e.error_rate >= 0.01 ? 'var(--red)' : 'var(--green)',
    },
    {
      label: 'Upstream p50 / p95 / p99',
      value: `${fmtMs(e.p50_upstream_ms, true)} / ${fmtMs(e.p95_upstream_ms, true)} / ${fmtMs(e.p99_upstream_ms, true)}`,
    },
  ]
  tooltip.hint = 'Кликните для просмотра методов маршрута'
  tooltip.visible = true
  updateTooltipPos(ev)
}

function onNodeEnter(ev: MouseEvent, n: DagNodeView) {
  if (dragState) return
  hoveredNode.value = n.name
  tooltip.kind = 'node'
  tooltip.title = n.name
  tooltip.subtitle = n.title && n.title !== n.name ? n.title : ''
  tooltip.protocol = n.badge
  tooltip.lines = [
    { label: 'Входящий поток', value: n.inCount > 0 ? fmtBothRates(n.inRps) : '— (источник)' },
    { label: 'Исходящий поток', value: n.outCount > 0 ? fmtBothRates(n.outRps) : '— (конечный)' },
    {
      label: 'Доля ошибок / макс p95',
      value: `${(n.errRate * 100).toFixed(2)}% · ${fmtMs(n.p95Ms, true)}`,
      tone: n.errRate >= 0.01 ? 'var(--red)' : 'var(--green)',
    },
  ]
  tooltip.hint = 'Клик — вызовы сервиса · Перетаскивание — сдвиг узла'
  tooltip.visible = true
  updateTooltipPos(ev)
}

function onGraphElemLeave() {
  hoveredEdgeKey.value = ''
  hoveredNode.value = ''
  tooltip.visible = false
}

// ── Лидерборды (Топ нагрузки, Топ медленных, Топ ошибок) ─

const topLoadItems = computed(() => {
  return (globalMethods.value?.top_rps || []).slice(0, 6)
})

const topSlowItems = computed(() => {
  const fromMethods = (globalMethods.value?.top_slow || []).slice(0, 6)
  if (fromMethods.length > 0) {
    return { mode: 'methods' as const, items: fromMethods }
  }
  // Фолбэк на маршруты для исторических окон, где у бакетов ещё нет лейбла method
  const fromEdges: MonitoringMethodStat[] = [...(topology.value?.edges || [])]
    .filter((e) => e.p95_upstream_ms > 0)
    .sort((a, b) => b.p95_upstream_ms - a.p95_upstream_ms)
    .slice(0, 6)
    .map((e) => ({
      caller: e.caller,
      target: e.target,
      protocol: e.protocol,
      method: 'все методы маршрута',
      rps: e.rps,
      error_rps: e.error_rps,
      error_rate: e.error_rate,
      p50_upstream_ms: e.p50_upstream_ms,
      p95_upstream_ms: e.p95_upstream_ms,
      p99_upstream_ms: e.p99_upstream_ms,
    }))
  return { mode: 'edges' as const, items: fromEdges }
})

const topErrorItems = computed(() => {
  const allWithErr = (globalMethods.value?.methods || []).filter((m) => m.error_rps > 0)
  const base = allWithErr.length > 0 ? [...allWithErr] : [...(globalMethods.value?.top_errors || [])]
  base.sort((a, b) => {
    if (errSortMode.value === 'rate') {
      return b.error_rate - a.error_rate || b.error_rps - a.error_rps
    }
    return b.error_rps - a.error_rps || b.error_rate - a.error_rate
  })
  return base.slice(0, 6)
})

function primaryErrorCode(m: MonitoringMethodStat): string {
  const bad = (m.codes || []).find((c) => c.status === 'error')
  return bad ? bad.code : ''
}

function onTopItemClick(m: MonitoringMethodStat, isEdgeFallback = false) {
  if (isEdgeFallback) {
    const edge = (topology.value?.edges || []).find(
      (e) => e.caller === m.caller && e.target === m.target && e.protocol === m.protocol,
    )
    if (edge) selectEdge(edge, true)
    return
  }
  selectMethodRow(m, true)
}

// ── Инспектор маршрута, методы и таблицы ────────────────

const activeScopeMethods = computed<MonitoringMethodStat[]>(() => {
  if (selectedCaller.value && selectedTarget.value && scopedMethods.value) {
    return scopedMethods.value
  }
  const all = globalMethods.value?.methods || []
  if (selectedCaller.value && selectedTarget.value) {
    return all.filter(
      (m) =>
        m.caller === selectedCaller.value &&
        m.target === selectedTarget.value &&
        (!selectedProtocol.value || m.protocol === selectedProtocol.value),
    )
  }
  if (selectedNode.value) {
    return all.filter((m) => {
      if (selectedNodeDir.value === 'in') return m.target === selectedNode.value
      if (selectedNodeDir.value === 'out') return m.caller === selectedNode.value
      return m.caller === selectedNode.value || m.target === selectedNode.value
    })
  }
  return all
})

const filteredSortedMethods = computed(() => {
  const q = methodSearch.value.trim().toLowerCase()
  const filtered = activeScopeMethods.value.filter(
    (m) =>
      !q ||
      m.method.toLowerCase().includes(q) ||
      m.caller.toLowerCase().includes(q) ||
      m.target.toLowerCase().includes(q) ||
      m.protocol.toLowerCase().includes(q),
  )

  const dir = methodSortAsc.value ? 1 : -1
  return [...filtered].sort((a, b) => {
    let diff = 0
    switch (methodSortCol.value) {
      case 'error_rate':
        diff = a.error_rate - b.error_rate || a.error_rps - b.error_rps
        break
      case 'p50':
        diff = a.p50_upstream_ms - b.p50_upstream_ms
        break
      case 'p95':
        diff = a.p95_upstream_ms - b.p95_upstream_ms
        break
      case 'p99':
        diff = a.p99_upstream_ms - b.p99_upstream_ms
        break
      default:
        diff = a.rps - b.rps
    }
    if (diff !== 0) return diff * dir
    return b.rps - a.rps || a.method.localeCompare(b.method)
  })
})

const maxScopeMethodRps = computed(() => {
  return Math.max(...activeScopeMethods.value.map((m) => m.rps), 0.0001)
})

const filteredEdges = computed(() => {
  const all = topology.value?.edges || []
  const q = methodSearch.value.trim().toLowerCase()
  return all.filter((e) => {
    if (selectedCaller.value && selectedTarget.value) {
      if (e.caller !== selectedCaller.value || e.target !== selectedTarget.value) return false
      if (selectedProtocol.value && e.protocol !== selectedProtocol.value) return false
    } else if (selectedNode.value) {
      if (selectedNodeDir.value === 'in' && e.target !== selectedNode.value) return false
      if (selectedNodeDir.value === 'out' && e.caller !== selectedNode.value) return false
      if (e.caller !== selectedNode.value && e.target !== selectedNode.value) return false
    }
    if (!q) return true
    return (
      e.caller.toLowerCase().includes(q) ||
      e.target.toLowerCase().includes(q) ||
      e.protocol.toLowerCase().includes(q)
    )
  })
})

function toggleMethodSort(col: MethodSortCol) {
  if (methodSortCol.value === col) {
    methodSortAsc.value = !methodSortAsc.value
  } else {
    methodSortCol.value = col
    methodSortAsc.value = false
  }
}

const inspectorSummary = computed(() => {
  if (selectedMethod.value) {
    const m = selectedMethod.value
    return {
      rps: m.rps,
      errRps: m.error_rps,
      errRate: m.error_rate,
      p95: m.p95_upstream_ms,
      p99: m.p99_upstream_ms,
    }
  }
  const edges = filteredEdges.value
  if (selectedCaller.value || selectedTarget.value || selectedNode.value) {
    const rps = edges.reduce((s, e) => s + e.rps, 0)
    const errRps = edges.reduce((s, e) => s + e.error_rps, 0)
    const errRate = rps > 0 ? Math.min(errRps / rps, 1) : 0
    const p95 = edges.length ? Math.max(...edges.map((e) => e.p95_upstream_ms)) : 0
    const p99 = edges.length ? Math.max(...edges.map((e) => e.p99_upstream_ms)) : 0
    return { rps, errRps, errRate, p95, p99 }
  }
  const sum = topology.value?.summary
  return {
    rps: sum?.total_rps || 0,
    errRps: sum?.error_rps || 0,
    errRate: sum?.error_rate || 0,
    p95: sum?.p95_upstream_ms || 0,
    p99: sum?.p99_upstream_ms || 0,
  }
})

// ── Графики временных рядов с area-заливкой и hover ─────

function buildChartCoords(
  vals: number[],
  width: number,
  height: number,
  maxVal: number,
): Array<{ x: number; y: number }> {
  if (vals.length === 0) return []
  const denom = maxVal > 0 ? maxVal : 1
  return vals.map((v, idx) => {
    const x = vals.length === 1 ? width / 2 : (idx / (vals.length - 1)) * width
    const y = height - Math.min(Math.max(v, 0) / denom, 1) * (height - 16) - 7
    return { x, y }
  })
}

function coordsToPolyline(pts: Array<{ x: number; y: number }>): string {
  return pts.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')
}

function coordsToArea(pts: Array<{ x: number; y: number }>, height: number): string {
  if (pts.length < 2) return ''
  const first = pts[0]!
  const last = pts[pts.length - 1]!
  const line = pts.map((p) => `L ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(' ')
  return `M ${first.x.toFixed(1)} ${height - 4} ${line} L ${last.x.toFixed(1)} ${height - 4} Z`
}

const rpsChart = computed(() => {
  const pts = series.value?.rps_points || []
  const mult = rateUnit.value === 'rpm' ? 60 : 1
  const okRaw = pts.map((p) => p.ok_rps)
  const errRaw = pts.map((p) => p.err_rps)
  const maxRaw = Math.max(...okRaw, ...errRaw, 0.0001) * 1.16

  const okCoords = buildChartCoords(okRaw, 560, 145, maxRaw)
  const errCoords = buildChartCoords(errRaw, 560, 145, maxRaw)

  const hIdx =
    rpsHoverIdx.value !== null && rpsHoverIdx.value >= 0 && rpsHoverIdx.value < pts.length
      ? rpsHoverIdx.value
      : null
  const hPt = hIdx !== null ? pts[hIdx]! : null

  return {
    hasData: pts.length > 1,
    count: pts.length,
    maxLabel: fmtRate(maxRaw, true),
    unitMult: mult,
    okLine: coordsToPolyline(okCoords),
    okArea: coordsToArea(okCoords, 145),
    errLine: coordsToPolyline(errCoords),
    errArea: coordsToArea(errCoords, 145),
    firstTime: pts.length ? formatTs(toNum(pts[0]!.ts_unix)) : '',
    lastTime: pts.length ? formatTs(toNum(pts[pts.length - 1]!.ts_unix)) : '',
    hoverX: hIdx !== null ? (okCoords[hIdx]?.x ?? 0) : null,
    hoverText: hPt
      ? `${formatTs(toNum(hPt.ts_unix))} · OK ${fmtRate(hPt.ok_rps, true)} · Err ${fmtRate(hPt.err_rps, true)}`
      : '',
  }
})

const latencyChart = computed(() => {
  const pts = series.value?.latency_points || []
  const p99Up = pts.map((p) => p.p99_upstream_ms || 0)
  const p95Up = pts.map((p) => p.p95_upstream_ms)
  const p50Up = pts.map((p) => p.p50_upstream_ms)
  const p95Ov = pts.map((p) => p.p95_overhead_ms)
  const maxVal = Math.max(...p99Up, ...p95Up, ...p50Up, ...p95Ov, 0.5) * 1.15

  const p99Coords = buildChartCoords(p99Up, 560, 145, maxVal)
  const p95Coords = buildChartCoords(p95Up, 560, 145, maxVal)
  const p50Coords = buildChartCoords(p50Up, 560, 145, maxVal)
  const ovCoords = buildChartCoords(p95Ov, 560, 145, maxVal)

  const hIdx =
    latHoverIdx.value !== null && latHoverIdx.value >= 0 && latHoverIdx.value < pts.length
      ? latHoverIdx.value
      : null
  const hPt = hIdx !== null ? pts[hIdx]! : null

  return {
    hasData: pts.length > 1,
    count: pts.length,
    maxLabel: fmtMs(maxVal, true),
    p99UpLine: coordsToPolyline(p99Coords),
    p95UpLine: coordsToPolyline(p95Coords),
    p95UpArea: coordsToArea(p95Coords, 145),
    p50UpLine: coordsToPolyline(p50Coords),
    p95OvLine: coordsToPolyline(ovCoords),
    firstTime: pts.length ? formatTs(toNum(pts[0]!.ts_unix)) : '',
    lastTime: pts.length ? formatTs(toNum(pts[pts.length - 1]!.ts_unix)) : '',
    hoverX: hIdx !== null ? (p95Coords[hIdx]?.x ?? 0) : null,
    hoverText: hPt
      ? `${formatTs(toNum(hPt.ts_unix))} · p95 ${fmtZeroMs(hPt.p95_upstream_ms)} · p50 ${fmtZeroMs(hPt.p50_upstream_ms)} · Spine ${fmtZeroMs(hPt.p95_overhead_ms)}`
      : '',
  }
})

function onChartMouseMove(ev: MouseEvent, totalPts: number, target: 'rps' | 'lat') {
  if (totalPts <= 1) return
  const el = ev.currentTarget as SVGSVGElement
  const rect = el.getBoundingClientRect()
  if (!rect.width) return
  const ratio = Math.min(1, Math.max(0, (ev.clientX - rect.left) / rect.width))
  const idx = Math.round(ratio * (totalPts - 1))
  if (target === 'rps') rpsHoverIdx.value = idx
  else latHoverIdx.value = idx
}

function codeBadgeClass(c: MonitoringCodeStat): string {
  if (c.status === 'error') return 'badge-red'
  return 'badge-muted'
}

function onKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && graphExpanded.value) {
    graphExpanded.value = false
  }
}

onMounted(() => {
  readUrlState()
  window.addEventListener('mousemove', onWindowMouseMove)
  window.addEventListener('mouseup', onWindowMouseUp)
  window.addEventListener('keydown', onKeyDown)
  void loadAll()
  timer = setInterval(() => {
    void loadAll()
  }, 12000)
})

onUnmounted(() => {
  window.removeEventListener('mousemove', onWindowMouseMove)
  window.removeEventListener('mouseup', onWindowMouseUp)
  window.removeEventListener('keydown', onKeyDown)
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div>
    <!-- Шапка страницы -->
    <div class="page-header">
      <div>
        <h1 class="page-title">Карта межсервисных вызовов и наблюдаемость</h1>
        <p class="page-subtitle">
          Живая топология потоков <code class="mono">caller → target → method</code>, лидерборды
          узких мест и раздельное измерение накладных расходов шины
        </p>
      </div>

      <div class="toolbar-group">
        <!-- Единицы измерения RPM / RPS -->
        <div class="seg-group" title="Единицы интенсивности потока">
          <button
            type="button"
            :class="['seg-btn', rateUnit === 'rpm' ? 'active' : '']"
            @click="setUnit('rpm')"
          >
            RPM
          </button>
          <button
            type="button"
            :class="['seg-btn', rateUnit === 'rps' ? 'active' : '']"
            @click="setUnit('rps')"
          >
            RPS
          </button>
        </div>

        <!-- Временное окно -->
        <div class="seg-group">
          <button
            v-for="w in (['5m', '15m', '1h', '24h'] as const)"
            :key="w"
            type="button"
            :class="['seg-btn mono', windowVal === w ? 'active' : '']"
            @click="setWindow(w)"
          >
            {{ w }}
          </button>
        </div>

        <button type="button" class="btn" @click="loadAll">
          {{ loading ? '...' : 'Обновить' }}
        </button>
      </div>
    </div>

    <div v-if="loadError" class="alert-error">{{ loadError }}</div>

    <div v-if="loading && !topology" class="card">
      <div class="empty-state">Загрузка метрик и карты вызовов...</div>
    </div>

    <div v-else-if="topology && !topology.prometheus_configured" class="alert-info">
      Переменная <code class="mono">PROMETHEUS_URL</code> не задана в
      <code class="mono">spine-core</code>. Метрики уже экспортируются каждым подом роутера на
      <code class="mono">:3003/metrics</code>; укажите <code class="mono">PROMETHEUS_URL</code> для
      отрисовки карты связей и детализации методов.
    </div>

    <div v-else-if="topology && !topology.prometheus_available" class="alert-error">
      Не удалось получить метрики из Prometheus:
      {{ topology.error_message || 'сервер недоступен' }}
    </div>

    <template v-if="topology && topology.prometheus_configured && topology.prometheus_available">
      <!-- Верхние KPI-карточки -->
      <div class="kpi-grid">
        <div class="kpi-card">
          <div class="kpi-label">Суммарный поток ({{ rateUnit.toUpperCase() }})</div>
          <div class="kpi-value mono">{{ fmtRate(topology.summary?.total_rps) }}</div>
          <div class="kpi-sub">
            Связей: {{ topology.edges.length }} · In-flight:
            {{ Math.round(topology.summary?.active_requests || 0) }}
          </div>
        </div>

        <div class="kpi-card">
          <div class="kpi-label">Доля ошибок</div>
          <div
            class="kpi-value mono"
            :style="{
              color: (topology.summary?.error_rate || 0) > 0.01 ? 'var(--red)' : 'var(--green)',
            }"
          >
            {{ ((topology.summary?.error_rate || 0) * 100).toFixed(2) }}%
          </div>
          <div class="kpi-sub mono">
            Сбоев: {{ fmtRate(topology.summary?.error_rps) }}
          </div>
        </div>

        <div class="kpi-card">
          <div class="kpi-label">Upstream Duration (сервисы)</div>
          <div class="kpi-value mono">p95 {{ fmtZeroMs(topology.summary?.p95_upstream_ms) }}</div>
          <div class="kpi-sub mono">
            p50 {{ fmtZeroMs(topology.summary?.p50_upstream_ms) }} · p99
            {{ fmtZeroMs(topology.summary?.p99_upstream_ms) }}
          </div>
        </div>

        <div class="kpi-card highlight">
          <div class="kpi-label">Proxy Overhead (сама шина Spine)</div>
          <div class="kpi-value mono" style="color: #34d399">
            p95 {{ fmtZeroMs(topology.summary?.p95_overhead_ms) }}
          </div>
          <div class="kpi-sub mono">
            p50 {{ fmtZeroMs(topology.summary?.p50_overhead_ms) }} · p99
            {{ fmtZeroMs(topology.summary?.p99_overhead_ms) }}
          </div>
        </div>
      </div>

      <!-- Интерактивный DAG-граф потоков -->
      <div :class="['card graph-card', graphExpanded ? 'graph-expanded' : '']">
        <div class="graph-toolbar">
          <div class="toolbar-group">
            <span style="font-weight: 650; font-size: 14.5px">Топология вызовов</span>

            <template v-if="selectedCaller && selectedTarget">
              <span class="badge badge-blue mono">
                {{ selectedCaller }} → {{ selectedTarget }}
                <template v-if="selectedProtocol">({{ selectedProtocol.toUpperCase() }})</template>
              </span>
              <button type="button" class="btn btn-sm" @click="scrollToInspector">
                Методы ↓
              </button>
              <button type="button" class="btn btn-sm" @click="clearSelection">Сбросить ✕</button>
            </template>
            <template v-else-if="selectedNode">
              <span class="badge badge-blue mono">Сервис: {{ selectedNode }}</span>
              <button type="button" class="btn btn-sm" @click="scrollToInspector">
                Методы ↓
              </button>
              <button type="button" class="btn btn-sm" @click="clearSelection">Сбросить ✕</button>
            </template>
          </div>

          <div class="toolbar-group">
            <!-- Раскраска дуг -->
            <div class="seg-group seg-sm" title="Режим раскраски связей">
              <button
                type="button"
                :class="['seg-btn', colorMode === 'health' ? 'active' : '']"
                @click="colorMode = 'health'"
              >
                Здоровье
              </button>
              <button
                type="button"
                :class="['seg-btn', colorMode === 'latency' ? 'active' : '']"
                @click="colorMode = 'latency'"
              >
                Задержки
              </button>
              <button
                type="button"
                :class="['seg-btn', colorMode === 'protocol' ? 'active' : '']"
                @click="colorMode = 'protocol'"
              >
                Протокол
              </button>
            </div>

            <!-- Подписи на дугах -->
            <div class="seg-group seg-sm" title="Метки на связях">
              <button
                type="button"
                :class="['seg-btn', labelMode === 'auto' ? 'active' : '']"
                @click="labelMode = 'auto'"
              >
                Авто
              </button>
              <button
                type="button"
                :class="['seg-btn', labelMode === 'all' ? 'active' : '']"
                @click="labelMode = 'all'"
              >
                Все
              </button>
              <button
                type="button"
                :class="['seg-btn', labelMode === 'none' ? 'active' : '']"
                @click="labelMode = 'none'"
              >
                Скрыть
              </button>
            </div>

            <!-- Управление потоком и зумом -->
            <button
              type="button"
              class="btn btn-sm"
              title="Пауза / запуск анимации трафика"
              @click="flowPaused = !flowPaused"
            >
              {{ flowPaused ? '▶ Поток' : '⏸ Поток' }}
            </button>

            <div class="seg-group seg-sm">
              <button type="button" class="seg-btn mono" title="Отдалить" @click="adjustZoom(0.85)">
                −
              </button>
              <button
                type="button"
                class="seg-btn mono"
                title="Сбросить масштаб и позиции узлов"
                @click="resetGraphView"
              >
                {{ Math.round(zoom * 100) }}%
              </button>
              <button
                type="button"
                class="seg-btn mono"
                title="Приблизить"
                @click="adjustZoom(1.18)"
              >
                +
              </button>
            </div>

            <button
              type="button"
              class="btn btn-sm"
              @click="graphExpanded = !graphExpanded"
            >
              {{ graphExpanded ? 'Свернуть' : '⛶ Развернуть' }}
            </button>
          </div>
        </div>

        <div v-if="topology.edges.length === 0" class="empty-state">
          За выбранное окно ({{ windowVal }}) вызовов через роутер не зафиксировано.
        </div>

        <div
          v-else
          ref="graphWrapRef"
          class="graph-canvas-wrap"
          @mousedown="onCanvasMouseDown"
          @wheel="onGraphWheel"
        >
          <svg
            ref="svgRef"
            :viewBox="`0 0 ${dagLayout.width} ${dagLayout.height}`"
            :class="['dag-svg', flowPaused ? 'flow-paused' : '']"
          >
            <defs>
              <pattern id="spineDotGrid" width="24" height="24" patternUnits="userSpaceOnUse">
                <circle cx="2" cy="2" r="1" fill="#293752" opacity="0.55" />
              </pattern>
              <radialGradient id="spineAmbientGlow" cx="50%" cy="45%" r="55%">
                <stop offset="0%" stop-color="#3b82f6" stop-opacity="0.08" />
                <stop offset="100%" stop-color="#0b0f17" stop-opacity="0" />
              </radialGradient>
              <linearGradient id="spineNodeFill" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#172033" />
                <stop offset="100%" stop-color="#0f1624" />
              </linearGradient>
              <linearGradient id="spineNodeSelectedFill" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#1d2c4a" />
                <stop offset="100%" stop-color="#121b2e" />
              </linearGradient>
            </defs>

            <rect x="0" y="0" :width="dagLayout.width" :height="dagLayout.height" fill="url(#spineDotGrid)" />
            <rect x="0" y="0" :width="dagLayout.width" :height="dagLayout.height" fill="url(#spineAmbientGlow)" />

            <g
              :transform="`translate(${pan.x + (dagLayout.width * (1 - zoom)) / 2}, ${pan.y + (dagLayout.height * (1 - zoom)) / 2}) scale(${zoom})`"
            >
              <!-- Подписи колонок слоёв -->
              <text
                v-for="(lh, idx) in dagLayout.layerHeaders"
                :key="`lh-${idx}`"
                :x="lh.x"
                y="22"
                text-anchor="middle"
                fill="#64748b"
                font-size="10.5"
                font-weight="600"
                letter-spacing="0.08em"
              >
                {{ lh.label }}
              </text>

              <!-- Дуги вызовов -->
              <g
                v-for="lnk in orderedLinks"
                :key="lnk.key"
                class="dag-edge-group"
                :opacity="isLinkFocused(lnk) ? 1 : 0.14"
                @mousedown.stop
                @mouseenter="onEdgeEnter($event, lnk)"
                @mousemove="updateTooltipPos"
                @mouseleave="onGraphElemLeave"
                @click.stop="selectEdge(lnk.edge, false)"
              >
                <!-- Широкая невидимая зона для удобного клика и наведения -->
                <path :d="lnk.path" fill="none" stroke="transparent" stroke-width="18" />

                <!-- Мягкий ореол выбранной или аварийной дуги -->
                <path
                  v-if="isLinkSelected(lnk) || lnk.edge.error_rate >= 0.05"
                  :d="lnk.path"
                  fill="none"
                  :stroke="lnk.color"
                  :stroke-width="lnk.strokeW + 5"
                  stroke-opacity="0.18"
                  stroke-linecap="round"
                />

                <!-- Базовая линия -->
                <path
                  :d="lnk.path"
                  fill="none"
                  :stroke="lnk.color"
                  :stroke-width="lnk.strokeW"
                  :stroke-opacity="isLinkSelected(lnk) ? 0.92 : 0.46"
                  stroke-linecap="round"
                  class="dag-edge-line"
                />

                <!-- Бегущие импульсы живого трафика -->
                <path
                  v-if="isLinkFocused(lnk)"
                  :d="lnk.path"
                  fill="none"
                  :stroke="lnk.color"
                  :stroke-width="Math.max(2, lnk.strokeW * 0.78)"
                  stroke-dasharray="6 20"
                  stroke-linecap="round"
                  class="edge-flow-anim"
                  :style="{ '--flow-dur': lnk.flowDur }"
                />

                <!-- Входная точка-стрелка на грани целевого узла -->
                <circle
                  :cx="lnk.targetDotX"
                  :cy="lnk.targetDotY"
                  :r="isLinkSelected(lnk) ? 4.2 : 3.2"
                  :fill="lnk.color"
                  class="dag-edge-dot"
                />

                <!-- Чистая капсула с метрикой на дуге -->
                <g
                  v-if="lnk.showLabel || isLinkSelected(lnk) || hoveredEdgeKey === lnk.key"
                  :transform="`translate(${lnk.labelX}, ${lnk.labelY})`"
                >
                  <rect
                    :x="-lnk.labelW / 2"
                    y="-10.5"
                    :width="lnk.labelW"
                    height="21"
                    rx="10.5"
                    fill="#0b0f17"
                    fill-opacity="0.92"
                    :stroke="isLinkSelected(lnk) ? lnk.color : '#293752'"
                    :stroke-width="isLinkSelected(lnk) ? 1.5 : 1"
                  />
                  <text
                    x="0"
                    y="0.5"
                    text-anchor="middle"
                    dominant-baseline="central"
                    fill="#dce6f5"
                    font-size="11"
                    font-family="ui-monospace, SFMono-Regular, Menlo, monospace"
                  >
                    {{ lnk.labelText }}
                  </text>
                </g>
              </g>

              <!-- Карточки узлов (сервисов) -->
              <g
                v-for="node in dagLayout.nodes"
                :key="node.name"
                class="dag-node-group"
                :transform="`translate(${node.x}, ${node.y})`"
                :opacity="isNodeFocused(node.name) ? 1 : 0.2"
                @mousedown="onNodeMouseDown($event, node)"
                @mouseenter="onNodeEnter($event, node)"
                @mousemove="updateTooltipPos"
                @mouseleave="onGraphElemLeave"
              >
                <!-- Пульсирующий ореол для сервисов с высокой долей ошибок -->
                <rect
                  v-if="node.critical"
                  x="-4"
                  y="-4"
                  :width="NODE_W + 8"
                  :height="NODE_H + 8"
                  rx="14"
                  fill="none"
                  stroke="#ef4444"
                  stroke-width="1.8"
                  class="node-pulse-halo"
                />

                <!-- Основной корпус карточки -->
                <rect
                  x="0"
                  y="0"
                  :width="NODE_W"
                  :height="NODE_H"
                  rx="11"
                  :class="[
                    'dag-node-card',
                    selectedNode === node.name ? 'is-selected' : '',
                    node.critical ? 'is-critical' : '',
                  ]"
                  :fill="
                    selectedNode === node.name
                      ? 'url(#spineNodeSelectedFill)'
                      : 'url(#spineNodeFill)'
                  "
                  :stroke="
                    selectedNode === node.name
                      ? '#60a5fa'
                      : node.critical
                        ? '#ef4444'
                        : '#2b3a55'
                  "
                  :stroke-width="selectedNode === node.name || node.critical ? 1.9 : 1.2"
                />

                <!-- Левая цветовая полоска здоровья -->
                <rect
                  x="3.5"
                  y="11"
                  width="3"
                  :height="NODE_H - 22"
                  rx="1.5"
                  :fill="node.statusColor"
                />

                <!-- Точка статуса и название сервиса -->
                <circle cx="17" cy="22" r="4" :fill="node.statusColor" />
                <text
                  x="27"
                  y="22.5"
                  dominant-baseline="central"
                  fill="#eef4fc"
                  font-size="12.5"
                  font-weight="600"
                  font-family="ui-monospace, SFMono-Regular, Menlo, monospace"
                >
                  {{ node.shortName }}
                </text>

                <!-- Бейдж типа узла (K8S / EXT / SRC) -->
                <rect
                  :x="NODE_W - 42"
                  y="12.5"
                  width="33"
                  height="17"
                  rx="4.5"
                  :fill="
                    node.badgeTone === 'ext'
                      ? 'rgba(245, 158, 11, 0.16)'
                      : node.badgeTone === 'k8s'
                        ? 'rgba(59, 130, 246, 0.15)'
                        : 'rgba(148, 163, 184, 0.13)'
                  "
                />
                <text
                  :x="NODE_W - 25.5"
                  y="21.5"
                  text-anchor="middle"
                  dominant-baseline="central"
                  :fill="
                    node.badgeTone === 'ext'
                      ? '#fbbf24'
                      : node.badgeTone === 'k8s'
                        ? '#60a5fa'
                        : '#94a3b8'
                  "
                  font-size="10"
                  font-weight="700"
                  font-family="ui-monospace, SFMono-Regular, Menlo, monospace"
                >
                  {{ node.badge }}
                </text>

                <!-- Нижняя строка мини-метрик узла -->
                <text
                  x="14"
                  y="46"
                  dominant-baseline="central"
                  fill="#93a3bf"
                  font-size="11.2"
                  font-family="ui-monospace, SFMono-Regular, Menlo, monospace"
                >
                  {{ node.subText }}
                </text>

                <text
                  v-if="node.errText"
                  :x="NODE_W - 10"
                  y="46"
                  text-anchor="end"
                  dominant-baseline="central"
                  :fill="node.statusColor"
                  font-size="11.2"
                  font-weight="700"
                  font-family="ui-monospace, SFMono-Regular, Menlo, monospace"
                >
                  {{ node.errText }}
                </text>
              </g>
            </g>
          </svg>

          <!-- Плавающий тултип -->
          <Transition name="tooltip-fade">
            <div
              v-if="tooltip.visible"
              class="graph-tooltip"
              :style="{ left: `${tooltip.x}px`, top: `${tooltip.y}px` }"
            >
              <div class="graph-tooltip-head">
                <div>
                  <div class="mono" style="font-weight: 650; color: #fff">{{ tooltip.title }}</div>
                  <div
                    v-if="tooltip.subtitle"
                    style="font-size: 11.5px; color: var(--text-muted); margin-top: 1px"
                  >
                    {{ tooltip.subtitle }}
                  </div>
                </div>
                <span class="badge badge-blue mono">{{ tooltip.protocol }}</span>
              </div>
              <div class="graph-tooltip-rows">
                <div v-for="(ln, idx) in tooltip.lines" :key="idx" class="graph-tooltip-row">
                  <span>{{ ln.label }}</span>
                  <span class="mono" :style="{ color: ln.tone || 'var(--text)' }">
                    {{ ln.value }}
                  </span>
                </div>
              </div>
              <div class="graph-tooltip-hint">{{ tooltip.hint }}</div>
            </div>
          </Transition>

          <!-- Нижняя строка легенды -->
          <div class="graph-footer-bar">
            <div class="graph-legend">
              <template v-if="colorMode === 'protocol'">
                <span><i style="background: #3b82f6"></i>HTTP</span>
                <span><i style="background: #8b5cf6"></i>gRPC</span>
              </template>
              <template v-else-if="colorMode === 'latency'">
                <span><i style="background: #10b981"></i>&lt; 250 ms</span>
                <span><i style="background: #f59e0b"></i>250 ms – 1 s</span>
                <span><i style="background: #ef4444"></i>&ge; 1 s</span>
              </template>
              <template v-else>
                <span><i style="background: #3b82f6"></i>HTTP OK</span>
                <span><i style="background: #8b5cf6"></i>gRPC OK</span>
                <span><i style="background: #f59e0b"></i>&ge;1% err / &ge;1s</span>
                <span><i style="background: #ef4444"></i>&ge;5% ошибок</span>
              </template>
            </div>
            <div class="graph-hint-text">
              Клик по связи или узлу — детализация методов · Перетаскивание — панорама и расстановка
              узлов
            </div>
          </div>
        </div>
      </div>

      <!-- 3 карточки-лидерборда (Топ нагрузки, Топ медленных, Топ ошибок) -->
      <div v-if="topology.edges.length > 0" class="tops-grid">
        <!-- 1. Топ по нагрузке -->
        <div class="card top-card">
          <div class="top-card-header">
            <div>
              <div class="top-card-title">Топ по нагрузке</div>
              <div class="top-card-sub">Самые вызываемые методы шины</div>
            </div>
            <span class="badge badge-blue mono">{{ rateUnit.toUpperCase() }}</span>
          </div>

          <div v-if="topLoadItems.length === 0" class="empty-state" style="padding: 20px 10px">
            Нет данных по методам
          </div>
          <div v-else class="top-list">
            <div
              v-for="item in topLoadItems"
              :key="`load-${methodKeyOf(item)}`"
              :class="[
                'top-row',
                selectedMethod && methodKeyOf(selectedMethod) === methodKeyOf(item)
                  ? 'active'
                  : '',
              ]"
              @mouseenter="hoveredEdgeKey = edgeKeyOf(item.caller, item.target, item.protocol)"
              @mouseleave="hoveredEdgeKey = ''"
              @click="onTopItemClick(item, false)"
            >
              <div class="top-row-top">
                <span class="mono top-route">
                  {{ item.caller }} <span class="muted-arrow">→</span>
                  <strong>{{ item.target }}</strong>
                </span>
                <span class="mono top-metric" style="color: #60a5fa">
                  {{ fmtRate(item.rps, true) }}
                </span>
              </div>
              <div class="top-row-mid mono" :title="item.method">
                <span :class="['proto-mini', item.protocol === 'grpc' ? 'grpc' : 'http']">
                  {{ item.protocol }}
                </span>
                <span class="truncate">{{ item.method }}</span>
              </div>
              <div class="mini-bar-track">
                <div
                  class="mini-bar-fill"
                  :style="{
                    width: `${Math.max(6, Math.round((item.rps / (topLoadItems[0]?.rps || 1)) * 100))}%`,
                    background: '#3b82f6',
                  }"
                ></div>
              </div>
            </div>
          </div>
        </div>

        <!-- 2. Топ медленных запросов -->
        <div class="card top-card">
          <div class="top-card-header">
            <div>
              <div class="top-card-title">Топ медленных запросов</div>
              <div class="top-card-sub">
                {{
                  topSlowItems.mode === 'methods'
                    ? 'Ранжирование методов по Upstream p95'
                    : 'По маршрутам (ожидание бакетов методов)'
                }}
              </div>
            </div>
            <span class="badge badge-amber mono">p95 / p99</span>
          </div>

          <div
            v-if="topSlowItems.items.length === 0"
            class="empty-state"
            style="padding: 20px 10px"
          >
            Нет данных о задержках
          </div>
          <div v-else class="top-list">
            <div
              v-for="item in topSlowItems.items"
              :key="`slow-${methodKeyOf(item)}`"
              :class="[
                'top-row',
                selectedMethod && methodKeyOf(selectedMethod) === methodKeyOf(item)
                  ? 'active'
                  : '',
              ]"
              @mouseenter="hoveredEdgeKey = edgeKeyOf(item.caller, item.target, item.protocol)"
              @mouseleave="hoveredEdgeKey = ''"
              @click="onTopItemClick(item, topSlowItems.mode === 'edges')"
            >
              <div class="top-row-top">
                <span class="mono top-route">
                  {{ item.caller }} <span class="muted-arrow">→</span>
                  <strong>{{ item.target }}</strong>
                </span>
                <span class="mono top-metric" :style="{ color: latencyColor(item.p95_upstream_ms) }">
                  p95 {{ fmtMs(item.p95_upstream_ms, true) }}
                </span>
              </div>
              <div class="top-row-mid mono" :title="item.method">
                <span :class="['proto-mini', item.protocol === 'grpc' ? 'grpc' : 'http']">
                  {{ item.protocol }}
                </span>
                <span class="truncate">{{ item.method }}</span>
                <span class="top-p99-tag">p99 {{ fmtMs(item.p99_upstream_ms, true) }}</span>
              </div>
              <div class="mini-bar-track">
                <div
                  class="mini-bar-fill"
                  :style="{
                    width: `${Math.max(6, Math.round((item.p95_upstream_ms / (topSlowItems.items[0]?.p95_upstream_ms || 1)) * 100))}%`,
                    background: latencyColor(item.p95_upstream_ms),
                  }"
                ></div>
              </div>
            </div>
          </div>
        </div>

        <!-- 3. Топ по ошибкам -->
        <div class="card top-card">
          <div class="top-card-header">
            <div>
              <div class="top-card-title">Топ по ошибкам</div>
              <div class="top-card-sub">Ручки со сбоями и кодами отказа</div>
            </div>
            <div class="seg-group seg-xs">
              <button
                type="button"
                :class="['seg-btn', errSortMode === 'count' ? 'active' : '']"
                @click="errSortMode = 'count'"
              >
                Поток
              </button>
              <button
                type="button"
                :class="['seg-btn', errSortMode === 'rate' ? 'active' : '']"
                @click="errSortMode = 'rate'"
              >
                %
              </button>
            </div>
          </div>

          <div v-if="topErrorItems.length === 0" class="empty-state" style="padding: 20px 10px">
            За окно {{ windowVal }} ошибок не зафиксировано
          </div>
          <div v-else class="top-list">
            <div
              v-for="item in topErrorItems"
              :key="`err-${methodKeyOf(item)}`"
              :class="[
                'top-row',
                selectedMethod && methodKeyOf(selectedMethod) === methodKeyOf(item)
                  ? 'active'
                  : '',
              ]"
              @mouseenter="hoveredEdgeKey = edgeKeyOf(item.caller, item.target, item.protocol)"
              @mouseleave="hoveredEdgeKey = ''"
              @click="onTopItemClick(item, false)"
            >
              <div class="top-row-top">
                <span class="mono top-route">
                  {{ item.caller }} <span class="muted-arrow">→</span>
                  <strong>{{ item.target }}</strong>
                </span>
                <span class="mono top-metric" style="color: #f87171">
                  {{ (item.error_rate * 100).toFixed(1) }}% · {{ fmtRate(item.error_rps, true) }}
                </span>
              </div>
              <div class="top-row-mid mono" :title="item.method">
                <span :class="['proto-mini', item.protocol === 'grpc' ? 'grpc' : 'http']">
                  {{ item.protocol }}
                </span>
                <span class="truncate">{{ item.method }}</span>
                <span v-if="primaryErrorCode(item)" class="err-code-pill">
                  {{ primaryErrorCode(item) }}
                </span>
              </div>
              <div class="mini-bar-track">
                <div
                  class="mini-bar-fill"
                  :style="{
                    width: `${Math.max(6, Math.round(item.error_rate * 100))}%`,
                    background: '#ef4444',
                  }"
                ></div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Детальный Инспектор маршрута, графики временных рядов и таблица конкретных методов -->
      <div
        ref="inspectorRef"
        :class="[
          'card inspector-card',
          selectedCaller || selectedNode || selectedMethod ? 'inspector-focused' : '',
        ]"
      >
        <!-- Хлебные крошки и KPI выбранного среза -->
        <div class="inspector-header">
          <div>
            <div class="breadcrumbs mono">
              <button
                type="button"
                :class="['crumb-btn', !selectedCaller && !selectedNode ? 'current' : '']"
                @click="clearSelection"
              >
                Вся шина
              </button>

              <template v-if="selectedCaller && selectedTarget">
                <span class="crumb-sep">/</span>
                <button
                  type="button"
                  :class="['crumb-btn', !selectedMethod ? 'current' : '']"
                  @click="clearMethodFocus"
                >
                  {{ selectedCaller }} → {{ selectedTarget }}
                  <template v-if="selectedProtocol">
                    ({{ selectedProtocol.toUpperCase() }})
                  </template>
                </button>
              </template>

              <template v-else-if="selectedNode">
                <span class="crumb-sep">/</span>
                <button
                  type="button"
                  :class="['crumb-btn', !selectedMethod ? 'current' : '']"
                  @click="clearMethodFocus"
                >
                  Сервис: {{ selectedNode }}
                </button>
              </template>

              <template v-if="selectedMethod">
                <span class="crumb-sep">/</span>
                <span class="crumb-current">{{ selectedMethod.method }}</span>
              </template>
            </div>

            <div class="inspector-title-row">
              <h2 class="inspector-title">
                <template v-if="selectedMethod">
                  Метод <code class="mono">{{ selectedMethod.method }}</code> на маршруте
                  <code class="mono">{{ selectedMethod.caller }} → {{ selectedMethod.target }}</code>
                </template>
                <template v-else-if="selectedCaller && selectedTarget">
                  Детализация маршрута
                  <code class="mono">{{ selectedCaller }} → {{ selectedTarget }}</code>
                </template>
                <template v-else-if="selectedNode">
                  Вызовы сервиса <code class="mono">{{ selectedNode }}</code>
                </template>
                <template v-else>Все маршруты и методы шины</template>
              </h2>

              <!-- Фильтр направления при выборе узла -->
              <div v-if="selectedNode && !selectedMethod" class="seg-group seg-xs">
                <button
                  type="button"
                  :class="['seg-btn', selectedNodeDir === 'all' ? 'active' : '']"
                  @click="
                    selectedNodeDir = 'all';
                    loadSeriesOnly()
                  "
                >
                  Все
                </button>
                <button
                  type="button"
                  :class="['seg-btn', selectedNodeDir === 'in' ? 'active' : '']"
                  @click="
                    selectedNodeDir = 'in';
                    loadSeriesOnly()
                  "
                >
                  Входящие
                </button>
                <button
                  type="button"
                  :class="['seg-btn', selectedNodeDir === 'out' ? 'active' : '']"
                  @click="
                    selectedNodeDir = 'out';
                    loadSeriesOnly()
                  "
                >
                  Исходящие
                </button>
              </div>
            </div>
          </div>

          <div class="toolbar-group">
            <span class="stat-chip mono">
              Поток: <strong>{{ fmtRate(inspectorSummary.rps, true) }}</strong>
            </span>
            <span class="stat-chip mono">
              Ошибки:
              <strong
                :style="{
                  color: inspectorSummary.errRate >= 0.01 ? 'var(--red)' : 'var(--green)',
                }"
              >
                {{ (inspectorSummary.errRate * 100).toFixed(2) }}%
              </strong>
            </span>
            <span v-if="inspectorSummary.p95 > 0" class="stat-chip mono">
              p95: <strong>{{ fmtMs(inspectorSummary.p95, true) }}</strong>
            </span>
            <button
              v-if="selectedCaller || selectedNode || selectedMethod"
              type="button"
              class="btn btn-sm"
              @click="clearSelection"
            >
              Сбросить фильтр
            </button>
          </div>
        </div>

        <!-- Векторные графики временных рядов для текущего выбора -->
        <div v-if="series && series.prometheus_available" class="charts-grid">
          <div class="chart-box">
            <div class="chart-head">
              <span style="font-weight: 600">
                Динамика потока ({{ rateUnit.toUpperCase() }}: OK vs Ошибки)
              </span>
              <span class="mono chart-readout">
                {{ rpsChart.hoverText || `max ${rpsChart.maxLabel}` }}
              </span>
            </div>

            <div v-if="!rpsChart.hasData" class="empty-state" style="padding: 28px 12px">
              Недостаточно точек за выбранное окно
            </div>
            <template v-else>
              <svg
                viewBox="0 0 560 145"
                preserveAspectRatio="none"
                class="series-svg"
                @mousemove="onChartMouseMove($event, rpsChart.count, 'rps')"
                @mouseleave="rpsHoverIdx = null"
              >
                <defs>
                  <linearGradient id="okAreaGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stop-color="#10b981" stop-opacity="0.26" />
                    <stop offset="100%" stop-color="#10b981" stop-opacity="0" />
                  </linearGradient>
                  <linearGradient id="errAreaGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stop-color="#ef4444" stop-opacity="0.28" />
                    <stop offset="100%" stop-color="#ef4444" stop-opacity="0" />
                  </linearGradient>
                </defs>
                <line
                  x1="0"
                  y1="72"
                  x2="560"
                  y2="72"
                  stroke="#1f2a3d"
                  stroke-dasharray="4 4"
                  vector-effect="non-scaling-stroke"
                />
                <path :d="rpsChart.okArea" fill="url(#okAreaGrad)" />
                <path :d="rpsChart.errArea" fill="url(#errAreaGrad)" />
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
                <line
                  v-if="rpsChart.hoverX !== null"
                  :x1="rpsChart.hoverX"
                  y1="0"
                  :x2="rpsChart.hoverX"
                  y2="145"
                  stroke="#94a3b8"
                  stroke-width="1"
                  stroke-dasharray="3 3"
                  vector-effect="non-scaling-stroke"
                />
              </svg>
              <div class="chart-foot">
                <span>{{ rpsChart.firstTime }}</span>
                <span>
                  <span style="color: #10b981">● OK</span> ·
                  <span style="color: #ef4444">● Ошибки</span>
                </span>
                <span>{{ rpsChart.lastTime }}</span>
              </div>
            </template>
          </div>

          <div class="chart-box">
            <div class="chart-head">
              <span style="font-weight: 600">Задержки: Upstream vs Spine Overhead</span>
              <span class="mono chart-readout">
                {{ latencyChart.hoverText || `max ${latencyChart.maxLabel}` }}
              </span>
            </div>

            <div v-if="!latencyChart.hasData" class="empty-state" style="padding: 28px 12px">
              Недостаточно точек о задержках для выбранного фильтра
            </div>
            <template v-else>
              <svg
                viewBox="0 0 560 145"
                preserveAspectRatio="none"
                class="series-svg"
                @mousemove="onChartMouseMove($event, latencyChart.count, 'lat')"
                @mouseleave="latHoverIdx = null"
              >
                <defs>
                  <linearGradient id="latAreaGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stop-color="#60a5fa" stop-opacity="0.22" />
                    <stop offset="100%" stop-color="#60a5fa" stop-opacity="0" />
                  </linearGradient>
                </defs>
                <line
                  x1="0"
                  y1="72"
                  x2="560"
                  y2="72"
                  stroke="#1f2a3d"
                  stroke-dasharray="4 4"
                  vector-effect="non-scaling-stroke"
                />
                <path :d="latencyChart.p95UpArea" fill="url(#latAreaGrad)" />
                <polyline
                  fill="none"
                  stroke="#f59e0b"
                  stroke-width="1.3"
                  stroke-opacity="0.7"
                  vector-effect="non-scaling-stroke"
                  :points="latencyChart.p99UpLine"
                />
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
                <line
                  v-if="latencyChart.hoverX !== null"
                  :x1="latencyChart.hoverX"
                  y1="0"
                  :x2="latencyChart.hoverX"
                  y2="145"
                  stroke="#94a3b8"
                  stroke-width="1"
                  stroke-dasharray="3 3"
                  vector-effect="non-scaling-stroke"
                />
              </svg>
              <div class="chart-foot">
                <span>{{ latencyChart.firstTime }}</span>
                <span class="chart-legend-inline">
                  <span style="color: #60a5fa">● p95</span>
                  <span style="color: #f59e0b">● p99</span>
                  <span style="color: #94a3b8">-- p50</span>
                  <span style="color: #34d399">● Spine p95</span>
                </span>
                <span>{{ latencyChart.lastTime }}</span>
              </div>
            </template>
          </div>
        </div>

        <!-- Переключатель вкладок таблиц (Конкретные методы / Сводка по связям) + Поиск -->
        <div class="toolbar" style="margin-top: 16px; margin-bottom: 12px">
          <div class="seg-group">
            <button
              type="button"
              :class="['seg-btn', inspectorTab === 'methods' ? 'active' : '']"
              @click="inspectorTab = 'methods'"
            >
              Конкретные методы ({{ filteredSortedMethods.length }})
            </button>
            <button
              type="button"
              :class="['seg-btn', inspectorTab === 'edges' ? 'active' : '']"
              @click="inspectorTab = 'edges'"
            >
              Связи сервисов ({{ filteredEdges.length }})
            </button>
          </div>

          <input
            v-model="methodSearch"
            type="text"
            class="input"
            style="width: 270px; max-width: 100%"
            placeholder="Поиск по методу, пути, сервису..."
          />
        </div>

        <!-- Таблица конкретных методов / эндпоинтов -->
        <Transition name="fade-fast" mode="out-in">
        <div v-if="inspectorTab === 'methods'" key="methods" class="table-wrap">
          <div v-if="filteredSortedMethods.length === 0" class="empty-state">
            Методы по заданному фильтру не найдены
          </div>
          <table v-else class="data-table">
            <thead>
              <tr>
                <th>Маршрут</th>
                <th>Протокол · Метод / Путь</th>
                <th class="sortable-th" @click="toggleMethodSort('rps')">
                  Нагрузка ({{ rateUnit.toUpperCase() }})
                  <span v-if="methodSortCol === 'rps'">{{ methodSortAsc ? '↑' : '↓' }}</span>
                </th>
                <th class="sortable-th" @click="toggleMethodSort('error_rate')">
                  Ошибки
                  <span v-if="methodSortCol === 'error_rate'">
                    {{ methodSortAsc ? '↑' : '↓' }}
                  </span>
                </th>
                <th class="sortable-th" @click="toggleMethodSort('p50')">
                  p50
                  <span v-if="methodSortCol === 'p50'">{{ methodSortAsc ? '↑' : '↓' }}</span>
                </th>
                <th class="sortable-th" @click="toggleMethodSort('p95')">
                  p95
                  <span v-if="methodSortCol === 'p95'">{{ methodSortAsc ? '↑' : '↓' }}</span>
                </th>
                <th class="sortable-th" @click="toggleMethodSort('p99')">
                  p99
                  <span v-if="methodSortCol === 'p99'">{{ methodSortAsc ? '↑' : '↓' }}</span>
                </th>
                <th>Коды ответов</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="m in filteredSortedMethods"
                :key="methodKeyOf(m)"
                :class="{
                  'row-selected':
                    selectedMethod !== null && methodKeyOf(selectedMethod) === methodKeyOf(m),
                }"
                style="cursor: pointer"
                @mouseenter="hoveredEdgeKey = edgeKeyOf(m.caller, m.target, m.protocol)"
                @mouseleave="hoveredEdgeKey = ''"
                @click="selectMethodRow(m, false)"
              >
                <td class="mono" style="white-space: nowrap">
                  <span style="font-weight: 600">{{ m.caller }}</span>
                  <span class="muted-arrow"> → </span>
                  <span style="font-weight: 600; color: #60a5fa">{{ m.target }}</span>
                </td>
                <td class="mono">
                  <div style="display: flex; align-items: center; gap: 7px">
                    <span
                      :class="['badge', m.protocol === 'grpc' ? 'badge-purple' : 'badge-blue']"
                    >
                      {{ m.protocol.toUpperCase() }}
                    </span>
                    <span style="word-break: break-all; font-weight: 500">{{ m.method }}</span>
                  </div>
                </td>
                <td class="mono" style="min-width: 140px; white-space: nowrap">
                  <div>{{ fmtRate(m.rps, true) }}</div>
                  <div class="mini-bar-track" style="margin-top: 5px">
                    <div
                      class="mini-bar-fill"
                      :style="{
                        width: `${Math.max(5, Math.round((m.rps / maxScopeMethodRps) * 100))}%`,
                        background: '#3b82f6',
                      }"
                    ></div>
                  </div>
                </td>
                <td class="mono" style="white-space: nowrap">
                  <span :class="['badge', m.error_rate > 0.01 ? 'badge-red' : 'badge-green']">
                    {{ (m.error_rate * 100).toFixed(2) }}%
                  </span>
                </td>
                <td class="mono" style="white-space: nowrap; color: var(--text-muted)">
                  {{ fmtMs(m.p50_upstream_ms) }}
                </td>
                <td
                  class="mono"
                  :style="{
                    whiteSpace: 'nowrap',
                    fontWeight: m.p95_upstream_ms >= 250 ? 600 : 400,
                    color:
                      m.p95_upstream_ms >= 1000
                        ? 'var(--red)'
                        : m.p95_upstream_ms >= 250
                          ? 'var(--amber)'
                          : 'var(--text)',
                  }"
                >
                  {{ fmtMs(m.p95_upstream_ms) }}
                </td>
                <td class="mono" style="white-space: nowrap; color: var(--text-muted)">
                  {{ fmtMs(m.p99_upstream_ms) }}
                </td>
                <td class="mono">
                  <div style="display: flex; flex-wrap: wrap; gap: 5px">
                    <span
                      v-for="c in m.codes || []"
                      :key="`${c.status}-${c.code}`"
                      :class="['badge', codeBadgeClass(c)]"
                    >
                      {{ c.code }}: {{ (c.share * 100).toFixed(c.share >= 0.1 ? 0 : 1) }}%
                    </span>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- Сводная таблица связей caller -> target -->
        <div v-else key="edges" class="table-wrap">
          <div v-if="filteredEdges.length === 0" class="empty-state">Связи не найдены</div>
          <table v-else class="data-table">
            <thead>
              <tr>
                <th>Caller (источник)</th>
                <th>Target (назначение)</th>
                <th>Протокол</th>
                <th>Поток ({{ rateUnit.toUpperCase() }})</th>
                <th>Ошибки</th>
                <th>Upstream p50</th>
                <th>Upstream p95</th>
                <th>Upstream p99</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="e in filteredEdges"
                :key="edgeKeyOf(e.caller, e.target, e.protocol)"
                :class="{
                  'row-selected':
                    selectedCaller === e.caller &&
                    selectedTarget === e.target &&
                    (!selectedProtocol || selectedProtocol === e.protocol),
                }"
                style="cursor: pointer"
                @mouseenter="hoveredEdgeKey = edgeKeyOf(e.caller, e.target, e.protocol)"
                @mouseleave="hoveredEdgeKey = ''"
                @click="selectEdge(e, false)"
              >
                <td class="mono" style="font-weight: 600">{{ e.caller }}</td>
                <td class="mono" style="font-weight: 600; color: #60a5fa">{{ e.target }}</td>
                <td>
                  <span :class="['badge', e.protocol === 'grpc' ? 'badge-purple' : 'badge-blue']">
                    {{ e.protocol.toUpperCase() }}
                  </span>
                </td>
                <td class="mono">{{ fmtRate(e.rps, true) }}</td>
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
        </Transition>
      </div>
    </template>
  </div>
</template>

<style scoped>
.seg-group {
  display: inline-flex;
  align-items: center;
  background: var(--bg);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-sm);
  padding: 2px;
  gap: 2px;
}

.seg-btn {
  border: none;
  background: transparent;
  color: var(--text-muted);
  height: 30px;
  padding: 0 11px;
  border-radius: 4px;
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition:
    background 0.14s ease,
    color 0.14s ease,
    transform 0.1s ease;
}

.seg-btn:hover {
  color: var(--text);
}

.seg-btn:active {
  transform: scale(0.96);
}

.seg-btn.active {
  background: var(--accent);
  color: #fff;
}

.seg-group.seg-sm .seg-btn {
  height: 24px;
  padding: 0 9px;
  font-size: 11.8px;
}

.seg-group.seg-xs .seg-btn {
  height: 22px;
  padding: 0 8px;
  font-size: 11px;
}

/* ── Граф ── */
.graph-card {
  margin-bottom: 16px;
  padding: 14px 16px 12px;
}

.graph-card.graph-expanded {
  position: fixed;
  inset: 14px;
  z-index: 95;
  margin: 0;
  display: flex;
  flex-direction: column;
  box-shadow: 0 28px 80px rgba(0, 0, 0, 0.78);
}

.graph-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.graph-canvas-wrap {
  position: relative;
  border: 1px solid var(--border);
  border-radius: 9px;
  background: #0a0e17;
  overflow: hidden;
  cursor: grab;
  user-select: none;
}

.graph-canvas-wrap:active {
  cursor: grabbing;
}

.graph-expanded .graph-canvas-wrap {
  flex: 1;
  display: flex;
  flex-direction: column;
}

.dag-svg {
  width: 100%;
  max-height: 540px;
  display: block;
}

.graph-expanded .dag-svg {
  max-height: none;
  flex: 1;
  height: 100%;
}

.dag-edge-group {
  cursor: pointer;
  transition: opacity 0.16s ease;
}

.dag-node-group {
  cursor: pointer;
  transition: opacity 0.16s ease;
}

.dag-edge-line {
  transition:
    stroke 0.2s ease,
    stroke-opacity 0.16s ease;
}

.dag-edge-dot {
  transition: fill 0.2s ease;
}

.dag-node-card {
  transition:
    stroke 0.16s ease,
    stroke-width 0.16s ease;
}

.dag-node-group:hover .dag-node-card:not(.is-selected):not(.is-critical) {
  stroke: #4b6591;
}

@keyframes spineFlowDash {
  to {
    stroke-dashoffset: -52;
  }
}

.edge-flow-anim {
  animation: spineFlowDash var(--flow-dur, 1.6s) linear infinite;
}

.flow-paused .edge-flow-anim {
  animation-play-state: paused;
}

@keyframes spineHaloPulse {
  0%,
  100% {
    stroke-opacity: 0.22;
  }
  50% {
    stroke-opacity: 0.72;
  }
}

.node-pulse-halo {
  animation: spineHaloPulse 2.1s ease-in-out infinite;
}

.flow-paused .node-pulse-halo {
  animation-play-state: paused;
}

.graph-tooltip {
  position: absolute;
  pointer-events: none;
  min-width: 245px;
  max-width: 310px;
  background: rgba(15, 22, 36, 0.96);
  border: 1px solid var(--border-strong);
  border-radius: 9px;
  padding: 10px 12px;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.6);
  z-index: 25;
}

.tooltip-fade-enter-active {
  transition:
    opacity 0.12s var(--ease-out),
    transform 0.12s var(--ease-out);
}

.tooltip-fade-leave-active {
  transition:
    opacity 0.08s ease,
    transform 0.08s ease;
}

.tooltip-fade-enter-from,
.tooltip-fade-leave-to {
  opacity: 0;
  transform: translateY(3px) scale(0.98);
}

.graph-tooltip-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding-bottom: 7px;
  border-bottom: 1px solid var(--border);
  margin-bottom: 7px;
}

.graph-tooltip-rows {
  display: flex;
  flex-direction: column;
  gap: 5px;
  font-size: 12px;
}

.graph-tooltip-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  color: var(--text-muted);
}

.graph-tooltip-hint {
  margin-top: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--border);
  font-size: 11px;
  color: var(--text-dim);
}

.graph-footer-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 8px 12px;
  border-top: 1px solid var(--border);
  background: rgba(18, 24, 38, 0.85);
  font-size: 11.5px;
  color: var(--text-muted);
}

.graph-legend {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}

.graph-legend span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.graph-legend i {
  width: 9px;
  height: 9px;
  border-radius: 999px;
  display: inline-block;
}

.graph-hint-text {
  color: var(--text-dim);
  font-size: 11.5px;
}

/* ── Лидерборды (Топы) ── */
.tops-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 330px), 1fr));
  gap: 14px;
  margin-bottom: 16px;
}

.top-card {
  padding: 15px 16px;
  display: flex;
  flex-direction: column;
}

.top-card-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding-bottom: 10px;
  margin-bottom: 10px;
  border-bottom: 1px solid var(--border);
}

.top-card-title {
  font-weight: 650;
  font-size: 14px;
}

.top-card-sub {
  font-size: 11.8px;
  color: var(--text-muted);
  margin-top: 2px;
}

.top-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.top-row {
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 7px;
  padding: 8px 10px;
  cursor: pointer;
  transition:
    border-color 0.15s ease,
    background-color 0.15s ease,
    transform 0.16s var(--ease-out),
    box-shadow 0.16s var(--ease-out);
}

.top-row:hover {
  border-color: #455c85;
  background: #101726;
  transform: translateY(-1px);
  box-shadow: 0 6px 16px rgba(0, 0, 0, 0.24);
}

.top-row.active {
  border-color: var(--accent);
  background: rgba(59, 130, 246, 0.1);
}

.top-row-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
}

.top-route {
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.top-route strong {
  color: var(--text);
}

.top-metric {
  font-weight: 650;
  flex-shrink: 0;
}

.top-row-mid {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 4px;
  font-size: 11.8px;
  color: #cbd5e1;
  min-width: 0;
}

.truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex: 1;
  min-width: 0;
}

.proto-mini {
  font-size: 9.8px;
  font-weight: 700;
  text-transform: uppercase;
  padding: 1px 5px;
  border-radius: 4px;
  flex-shrink: 0;
}

.proto-mini.http {
  background: var(--accent-soft);
  color: #60a5fa;
}

.proto-mini.grpc {
  background: var(--purple-soft);
  color: #c4b5fd;
}

.top-p99-tag {
  color: var(--text-dim);
  font-size: 11px;
  flex-shrink: 0;
}

.err-code-pill {
  font-size: 10.5px;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--red-soft);
  color: #fca5a5;
  flex-shrink: 0;
}

.mini-bar-track {
  width: 100%;
  height: 4px;
  background: #1b2436;
  border-radius: 999px;
  margin-top: 7px;
  overflow: hidden;
}

.mini-bar-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.25s ease;
}

.muted-arrow {
  color: var(--text-dim);
}

/* ── Инспектор маршрута и методов ── */
.inspector-card {
  transition: border-color 0.16s;
}

.inspector-card.inspector-focused {
  border-color: rgba(59, 130, 246, 0.55);
}

.inspector-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
  padding-bottom: 14px;
  margin-bottom: 14px;
  border-bottom: 1px solid var(--border);
}

.breadcrumbs {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12px;
}

.crumb-btn {
  border: none;
  background: transparent;
  color: #60a5fa;
  padding: 0;
  font-family: inherit;
  font-size: 12px;
  cursor: pointer;
}

.crumb-btn:hover {
  text-decoration: underline;
}

.crumb-btn.current {
  color: var(--text-muted);
  cursor: default;
  text-decoration: none;
}

.crumb-sep {
  color: var(--text-dim);
}

.crumb-current {
  color: var(--text);
  font-weight: 600;
}

.inspector-title-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  margin-top: 6px;
}

.inspector-title {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
}

.stat-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 5px 10px;
  font-size: 12px;
  color: var(--text-muted);
}

.stat-chip strong {
  color: var(--text);
}

.charts-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 380px), 1fr));
  gap: 14px;
}

.chart-box {
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 12px 14px;
}

.chart-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 8px;
  font-size: 13px;
}

.chart-readout {
  color: var(--text-muted);
  font-size: 11.5px;
}

.series-svg {
  width: 100%;
  height: 145px;
  display: block;
  cursor: crosshair;
}

.chart-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11.5px;
  color: var(--text-muted);
  margin-top: 6px;
}

.chart-legend-inline {
  display: inline-flex;
  gap: 10px;
  flex-wrap: wrap;
  justify-content: center;
}

.sortable-th {
  cursor: pointer;
  user-select: none;
  white-space: nowrap;
}

.sortable-th:hover {
  color: var(--text);
}
</style>
