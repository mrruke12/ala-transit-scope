<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  CancelAnalysis, GetAnalysisLayer, GetAnalysisResult, GetAnalysisStatus,
  GetConfig, GetMetadata, GetRoutes, ReleaseAnalysis, StartAnalysis,
} from '../wailsjs/go/desktop/Bridge'
import { desktop } from '../wailsjs/go/models'
import { EventsOn } from '../wailsjs/runtime/runtime'

const metadata = ref<desktop.Metadata>()
const settings = ref<desktop.ConfigSnapshot>()
const requestID = ref('')
const status = ref<desktop.JobStatus>()
const result = ref<desktop.AnalysisResult>()
const page = ref<desktop.LayerPage>()
const trips = ref<desktop.RouteComparison[]>()
const error = ref('')
const targetLat = ref(43.251)
const targetLon = ref(76.945)
const originLat = ref(43.232)
const originLon = ref(76.855)
const step = ref(150)
const busy = ref(false)
const completed = computed(() => status.value?.state === 'completed')
const running = computed(() => status.value?.state === 'running')
const labels: Record<string, string> = {
  loading: 'Загрузка транспортных данных',
  ready: 'Данные загружены',
  preparing: 'Подготовка',
  searching: 'Поиск маршрутов',
  evaluating: 'Расчёт сетки',
  aggregating: 'Агрегация',
  completed: 'Анализ завершён',
  cancelled: 'Анализ отменён',
  failed: 'Ошибка',
}
const unsubscribers: Array<() => void> = []
let metadataTimer: ReturnType<typeof setInterval> | undefined

function report(err: unknown) {
  error.value = err instanceof Error ? err.message : String(err)
}

async function loadMetadata() {
  try {
    metadata.value = await GetMetadata()
    if (metadata.value.state !== 'loading' && metadataTimer) {
      clearInterval(metadataTimer)
      metadataTimer = undefined
    }
    if (metadata.value.state === 'ready') settings.value = await GetConfig()
  } catch (err) {
    report(err)
  }
}

function acceptStatus(update: desktop.JobStatus) {
  if (update.id !== requestID.value) return
  const previous = status.value
  if (previous && update.state === 'running' &&
      (previous.state !== 'running' || previous.fraction > update.fraction)) return
  status.value = update
  if (update.state === 'completed' && previous?.state !== 'completed') void loadResult(update.id)
}

async function loadResult(id: string) {
  try {
    const response = await GetAnalysisResult(id)
    if (id === requestID.value) result.value = response
  } catch (err) {
    if (id === requestID.value) report(err)
  }
}

async function start() {
  busy.value = true
  error.value = ''
  try {
    const id = await StartAnalysis(desktop.AnalysisRequest.createFrom({
      targets: [{ id: 'goal-1', name: 'Цель', point: { lat: targetLat.value, lon: targetLon.value }, weight: 1 }],
      cellSizeMeters: step.value,
    }))
    requestID.value = id
    status.value = undefined
    result.value = undefined
    page.value = undefined
    trips.value = undefined
    acceptStatus(await GetAnalysisStatus(id))
  } catch (err) {
    report(err)
  } finally {
    busy.value = false
  }
}

async function cancel() {
  try {
    await CancelAnalysis(requestID.value)
  } catch (err) {
    report(err)
  }
}

async function loadLayer() {
  const id = requestID.value
  try {
    const response = await GetAnalysisLayer(desktop.LayerRequest.createFrom({
      analysisId: id, targetIndex: -1, scenario: 'optimistic', offset: 0, count: 0,
    }))
    if (id === requestID.value) page.value = response
  } catch (err) {
    if (id === requestID.value) report(err)
  }
}

async function loadRoutes() {
  const id = requestID.value
  try {
    const response = await GetRoutes(desktop.RoutesRequest.createFrom({
      analysisId: id, origin: { lat: originLat.value, lon: originLon.value },
    }))
    if (id === requestID.value) trips.value = response
  } catch (err) {
    if (id === requestID.value) report(err)
  }
}

async function release() {
  const id = requestID.value
  try {
    await ReleaseAnalysis(id)
    if (requestID.value !== id) return
    requestID.value = ''
    status.value = undefined
    result.value = undefined
    page.value = undefined
    trips.value = undefined
  } catch (err) {
    report(err)
  }
}

onMounted(() => {
  unsubscribers.push(EventsOn('engine.ready', () => { void loadMetadata() }))
  for (const event of ['started', 'progress', 'completed', 'cancelled', 'failed']) {
    unsubscribers.push(EventsOn('analysis.' + event, acceptStatus))
  }
  metadataTimer = setInterval(() => { void loadMetadata() }, 350)
  void loadMetadata()
})

onBeforeUnmount(() => {
  if (metadataTimer) clearInterval(metadataTimer)
  for (const unsubscribe of unsubscribers) unsubscribe()
})

function minutes(trip: desktop.Trip) {
  return trip.reachable ? (trip.totalSeconds / 60).toFixed(1) + ' мин' : 'Недостижимо'
}
</script>

<template>
  <main>
    <header>
      <h1>Almaty Transit Scope Analyzer</h1>
      <p id="dataset-state" :data-state="metadata?.state">{{ labels[metadata?.state ?? 'loading'] }}</p>
      <p v-if="metadata?.state === 'ready'">{{ metadata.routes }} маршрутов · {{ metadata.stops }} остановок</p>
      <p v-if="metadata?.error" role="alert">{{ metadata.error }}</p>
    </header>

    <form @submit.prevent="start">
      <fieldset>
        <legend>Анализ доступности</legend>
        <label>Широта цели <input v-model.number="targetLat" type="number" step="any" min="-90" max="90" required /></label>
        <label>Долгота цели <input v-model.number="targetLon" type="number" step="any" min="-180" max="180" required /></label>
        <label>Шаг сетки, м <input id="cell-size" v-model.number="step" type="number" min="1" step="any" required /></label>
      </fieldset>
      <div class="actions">
        <button id="start-analysis" type="submit" :disabled="!settings || busy || running">Запустить</button>
        <button id="cancel-analysis" type="button" :disabled="!running" @click="cancel">Отменить</button>
        <button id="release-analysis" type="button" :disabled="busy || !status || running" @click="release">Освободить результат</button>
      </div>
    </form>

    <section v-if="status" id="job-status" :data-state="status.state" :data-id="status.id" aria-live="polite">
      <strong>{{ labels[status.stage] ?? labels[status.state] ?? status.stage }}</strong>
      <progress :value="status.fraction" max="1" aria-label="Ход анализа"></progress>
      <span>{{ Math.round(status.fraction * 100) }} % · {{ status.elapsedMilliseconds }} мс</span>
      <p v-if="status.error" role="alert">{{ status.error }}</p>
    </section>
    <p v-if="error" role="alert">{{ error }}</p>

    <section v-if="completed && result?.grid">
      <h2>Результат</h2>
      <p id="result-grid" :data-width="result.grid.width" :data-height="result.grid.height">
        {{ result.grid.width }} × {{ result.grid.height }} ячеек · {{ result.searches }} поисков
      </p>
      <button id="fetch-layer" type="button" @click="loadLayer">Получить страницу сетки</button>
      <p v-if="page" id="layer-page" :data-count="page.seconds.length" :data-total="page.total">
        Загружено {{ page.seconds.length }} из {{ page.total }} ячеек.
        Достижимых на странице {{ page.reachable.filter(Boolean).length }}.
      </p>

      <form @submit.prevent="loadRoutes">
        <fieldset>
          <legend>Маршрут из точки</legend>
          <label>Широта начала <input v-model.number="originLat" type="number" step="any" min="-90" max="90" required /></label>
          <label>Долгота начала <input v-model.number="originLon" type="number" step="any" min="-180" max="180" required /></label>
        </fieldset>
        <button id="get-routes" type="submit">Получить маршруты</button>
      </form>
      <ul v-if="trips" id="route-result" :data-count="trips.length">
        <li v-for="trip in trips" :key="trip.target.id">
          {{ trip.target.name }} · оптимистично {{ minutes(trip.optimistic) }} · пессимистично {{ minutes(trip.pessimistic) }}
        </li>
      </ul>
    </section>
  </main>
</template>

<style>
:root { font: 15px/1.5 system-ui, sans-serif; color: #202d32; background: #f2f5f4; }
body { margin: 0; }
main { max-width: 730px; margin: 0 auto; padding: 24px; }
header, section, form { margin-bottom: 18px; }
h1 { font-size: 1.55rem; margin: 0 0 8px; }
h2 { font-size: 1.12rem; margin: 0 0 8px; }
p { margin: 6px 0; }
fieldset { display: flex; flex-wrap: wrap; gap: 12px; margin: 0 0 10px; border: 1px solid #b8c4c2; border-radius: 6px; }
label { display: grid; gap: 3px; }
input { width: 125px; padding: 5px; }
button { background: #fff; border: 1px solid #839794; border-radius: 4px; padding: 6px 10px; font: inherit; cursor: pointer; }
button:disabled { cursor: default; opacity: .55; }
.actions { display: flex; flex-wrap: wrap; gap: 8px; }
progress { display: block; width: 100%; height: 12px; margin: 7px 0; accent-color: #246958; }
#fetch-layer { margin-bottom: 10px; }
[role='alert'] { color: #9e3029; }
</style>
