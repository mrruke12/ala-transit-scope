<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { desktop } from '../wailsjs/go/models'
import { GetMetadata, GetConfig, UpdateConfig, GetDefaultConfig, StartAnalysis, GetAnalysisStatus, GetAnalysisResult, CancelAnalysis, ReleaseAnalysis } from '../wailsjs/go/desktop/Bridge'
import { EventsOn } from '../wailsjs/runtime/runtime'
import RouteExplorer from './RouteExplorer.vue'
import AccessibilityControls from './AccessibilityControls.vue'
import { useTargets } from './targets'

const selection = useTargets()
const { targets, area, mapError } = selection
const mapElement = ref<HTMLElement>()
const config = ref<desktop.Config>()
const status = ref<desktop.JobStatus>()
const result = ref<desktop.AnalysisResult>()
const id = ref('')
const error = ref('')
const pending = ref(false)
const revision = ref(0)
const startedRevision = ref(0)
const stale = computed(() => !!result.value && revision.value !== startedRevision.value)
const running = computed(() => pending.value || status.value?.state === 'running')
const cleanups: Array<() => void> = []
const stageLabels: Record<string,string> = {preparing:'Подготовка',searching:'Поиск маршрутов',evaluating:'Расчёт',aggregating:'Агрегация',completed:'Готово',cancelled:'Отменено',failed:'Ошибка'}
const basicKeys = ['walkKmh','minWaitMinutes','maxWaitMinutes','maxTripMinutes','cellSizeMeters']
const basicFields = computed(() => fields.filter(([key]) => basicKeys.includes(key)))
const advancedFields = computed(() => fields.filter(([key]) => !basicKeys.includes(key)))
let alive = true
let saveTimer: ReturnType<typeof setTimeout> | undefined
const fields: Array<[keyof desktop.Config, string]> = [
 ['walkKmh','Пешком, км/ч'],['busKmh','Автобус, км/ч'],['trolleybusKmh','Троллейбус, км/ч'],['metroKmh','Метро, км/ч'],
 ['minWaitMinutes','Минимум ожидания, мин'],['maxWaitMinutes','Максимум ожидания, мин'],
 ['maxTripMinutes','Предел поездки, мин'],['transferRadiusMeters','Пешая пересадка, м'],['accessRadiusMeters','Подход и выход, м'],
 ['cellSizeMeters','Ячейка, м'],['workers','Workers (0 — Auto)'],['maxCells','Лимит ячеек (0 — Auto)'],
]
watch([targets,config,area], () => { revision.value++ }, {deep:true, flush:'sync'})
watch(config, value => {
 if (!value) return
 if (saveTimer) clearTimeout(saveTimer)
 saveTimer = setTimeout(() => {
   try { localStorage.setItem('almaty-settings', JSON.stringify(value)) } catch(e) { fail(e) }
 }, 300)
}, {deep:true})
async function reset() {
 try {
   if (id.value) await ReleaseAnalysis(id.value)
   id.value = ''
   targets.value = []
   area.value = undefined
   result.value = undefined
   selection.clearOrigin()
   status.value = undefined
   error.value = ''
 } catch(e) { fail(e) }
}
function fail(e: unknown) { error.value = String(e) }
async function receive(s: desktop.JobStatus) {
 if (!alive || s.id !== id.value) return
 if (status.value?.state !== 'running' && status.value && s.state === 'running') return
 status.value = s
 if (s.state === 'completed') {
   const value = await GetAnalysisResult(s.id)
   if (s.id === id.value) result.value = value
 }
}
async function start() {
 pending.value = true
 error.value = ''
 try {
   if (!targets.value.length || targets.value.length > 3 || targets.value.some(t => !Number.isFinite(t.weight) || t.weight < 0)) throw new Error('Проверьте цели и веса')
   const input = JSON.parse(JSON.stringify(config.value))
   if (input.walkKmh <= 0 || input.busKmh <= 0 || input.trolleybusKmh <= 0 || input.metroKmh <= 0 ||
       input.cellSizeMeters <= 0 || input.maxTripMinutes <= 0 || input.walkingFactor < 1 ||
       input.minWaitMinutes > input.maxWaitMinutes || !Number.isInteger(input.workers) || !Number.isInteger(input.maxCells) ||
       Object.values(input).some(v => typeof v === 'number' && (!Number.isFinite(v) || v < 0))) throw new Error('Invalid transport settings')
   const submittedTargets = JSON.parse(JSON.stringify(targets.value))
   const submittedArea = area.value ? JSON.parse(JSON.stringify(area.value)) : undefined
   const snapshot = revision.value
   const saved = await UpdateConfig(input)
   void saved
   localStorage.setItem('almaty-settings', JSON.stringify(saved.settings))
   const newID = await StartAnalysis(desktop.AnalysisRequest.createFrom({
     targets: submittedTargets, area: submittedArea, viewRevision: String(snapshot),
   }))
   id.value = newID
   status.value = undefined
   result.value = undefined
   selection.clearOrigin()
   startedRevision.value = snapshot
   await receive(await GetAnalysisStatus(newID))
 } catch(e) { fail(e) } finally { pending.value = false }
}
async function cancel() { try { await CancelAnalysis(id.value) } catch(e) { fail(e) } }
async function defaults() { try { config.value = await GetDefaultConfig() } catch(e) { fail(e) } }
onMounted(async () => {
 selection.mount(mapElement.value!)
 for (const event of ['started','progress','completed','failed','cancelled']) {
   cleanups.push(EventsOn('analysis.'+event, (s: desktop.JobStatus) => { void receive(s).catch(fail) }))
 }
 try {
   let metadata = await GetMetadata()
   while(alive && metadata.state === 'loading') {
     await new Promise(r => setTimeout(r,150))
     metadata = await GetMetadata()
   }
   if (!alive) return
   if(metadata.state !== 'ready') throw new Error(metadata.error)
   if(metadata.coverage) selection.fit(metadata.coverage)
   config.value = (await GetConfig()).settings
   const stored = localStorage.getItem('almaty-settings')
   if(stored) {
     try { config.value = (await UpdateConfig(desktop.Config.createFrom(JSON.parse(stored)))).settings }
     catch(e) { fail(e) }
   }
 } catch(e) { fail(e) }
})
onBeforeUnmount(() => { alive=false; if(saveTimer) clearTimeout(saveTimer); cleanups.forEach(f=>f()); selection.destroy() })
</script>

<template>
 <div class="workspace">
  <aside>
   <header class="panel-header">
    <div class="eyebrow">Планирование поездок</div>
    <h1>Доступность Алматы</h1>
    <p>Сравните время поездок до важных мест.</p>
   </header>
   <form id="analysis-form" @submit.prevent="start" class="panel-content">
    <section class="panel-section">
     <div class="section-heading"><h2>Ваши цели</h2><span>{{targets.length}} / 3</span></div>
     <p class="hint">{{targets.length ? 'Маркеры можно перетаскивать на карте.' : 'Нажмите на карту, чтобы добавить первую цель.'}}</p>
     <div v-for="(target,i) in targets" :key="target.id" class="target">
      <span class="target-number">{{i+1}}</span>
      <div class="target-body">
       <label :for="'goal-'+i">Название</label>
       <input :id="'goal-'+i" v-model="target.name" required />
       <div class="target-meta">
        <span>{{target.point.lat.toFixed(4)}}, {{target.point.lon.toFixed(4)}}</span>
        <label>Вес <input v-model.number="target.weight" type="number" min="0" step="any" required /></label>
       </div>
      </div>
      <button class="remove" type="button" :aria-label="'Удалить цель '+(i+1)" @click="targets.splice(i,1)">&times;</button>
     </div>
    </section>
    <section class="panel-section">
     <h2>Область расчёта</h2>
     <div class="segmented">
      <button type="button" :aria-pressed="!area" @click="area=undefined">Всё покрытие</button>
      <button type="button" :aria-pressed="!!area" @click="selection.selectArea()">Текущий вид</button>
     </div>
     <p v-if="area" class="hint">Область зафиксирована. Выберите текущий вид повторно после перемещения карты.</p>
    </section>
    <section v-if="config" class="panel-section">
     <h2>Параметры поездок</h2>
     <div class="field-grid">
      <label v-for="[key,label] in basicFields" :key="key">{{label}}<input v-model.number="config[key]" type="number" step="any" min="0" required /></label>
     </div>
     <label>Объединение целей
      <select v-model="config.aggregation"><option value="mean">Среднее время</option><option value="weighted_mean">С учётом веса целей</option><option value="max">Самая долгая поездка</option></select>
     </label>
     <details>
      <summary>Расширенные настройки</summary>
      <div class="field-grid">
       <label v-for="[key,label] in advancedFields" :key="key">{{label}}<input v-model.number="config[key]" type="number" step="any" min="0" required /></label>
      </div>
     </details>
     <button class="text-button" type="button" @click="defaults">Восстановить настройки</button>
    </section>
   <AccessibilityControls :result="result" :overlay="selection.overlay" :stale="stale" @inspect="value => selection.selecting.value = !value" />`n   <RouteExplorer :result="result" :stale="stale" :origin="selection.origin.value" @choosing="value=>selection.choosingOrigin.value=value" @display="selection.drawRoutes" />
   </form>
   <footer class="panel-footer">
    <div v-if="status" aria-live="polite">
     <div class="progress-heading"><strong>{{stageLabels[status.stage] ?? stageLabels[status.state] ?? status.stage}}</strong><span>{{(status.elapsedMilliseconds/1000).toFixed(1)}} s</span></div>
     <progress :value="status.fraction" max="1" />
    </div>
    <p v-if="stale" class="notice">Параметры изменены. Рассчитайте доступность заново.</p>
    <p v-if="result?.grid" class="hint">{{(result.grid.width*result.grid.height).toLocaleString('ru-RU')}} ячеек</p>
    <p v-if="status?.error || error" role="alert">{{error || status?.error}}</p>
    <div class="actions">
     <button v-if="running" class="primary" type="button" :disabled="pending" @click="cancel">Отменить расчёт</button>
     <button v-else class="primary" form="analysis-form" type="submit" :disabled="!config || !targets.length">Рассчитать доступность</button>
     <button class="secondary" type="button" :disabled="running" @click="reset">Сбросить</button>
    </div>
    <p v-if="mapError" role="alert">{{mapError}}</p>
    <p class="footnote">Пешие участки рассчитаны по сети OpenStreetMap. Внутри здания путь до выхода приближённый.</p>
   </footer>
  </aside>
  <div ref="mapElement" class="map" aria-label="Карта Алматы"></div>
 </div>
</template>

<style>
:root{font:14px/1.5 system-ui,sans-serif;color:#203b35;background:#f7f9f6}
body{margin:0}*{box-sizing:border-box}
.workspace{display:flex;height:100vh;height:100dvh}
aside{width:380px;flex-shrink:0;display:flex;flex-direction:column;background:#fafbf8;z-index:500;box-shadow:4px 0 22px #173f2812}
.panel-header{padding:24px 24px 18px;border-bottom:1px solid #e1e7df}
.eyebrow{font-size:11px;font-weight:650;letter-spacing:.07em;text-transform:uppercase;color:#648174}
h1{font-size:23px;letter-spacing:-.6px;margin:5px 0 6px}h2{font-size:15px;margin:0 0 12px}
p{margin:6px 0;color:#61736a}.panel-content{flex:1;min-height:0;overflow:auto;padding:0 24px}
.panel-section{padding:20px 0;border-bottom:1px solid #e1e7df}
.section-heading,.progress-heading{display:flex;justify-content:space-between;align-items:center}
.section-heading span{color:#798b80;font-size:12px}.section-heading h2{margin:0}
.hint{font-size:12px;line-height:1.6}.target{display:flex;gap:9px;align-items:flex-start;background:white;border:1px solid #dce5dc;border-radius:10px;padding:12px;margin-top:12px}
.target-number{display:grid;place-items:center;background:#e3efe5;color:#245d41;border-radius:50%;width:25px;height:25px;font-weight:700;flex-shrink:0;margin-top:18px}
.target-body{min-width:0;flex:1}.target-body>label{font-size:11px}.target-meta{display:flex;align-items:center;justify-content:space-between;gap:6px;font-size:10px;color:#77867c;margin-top:8px}
.target-meta label{display:flex;gap:5px;align-items:center;margin:0}.target-meta input{width:54px;padding:4px}
label{display:grid;gap:5px;margin:10px 0;color:#4e6659;font-size:12px}
input,select,button{font:inherit}input,select{width:100%;min-width:0;padding:9px 10px;border:1px solid #ccd9cc;border-radius:6px;background:#fff;color:#213d30}
input:focus,select:focus,button:focus-visible{outline:2px solid #488969;outline-offset:2px}
button{border:0;cursor:pointer;border-radius:6px;padding:10px 12px}button:disabled{opacity:.45;cursor:default}
.remove{padding:0 4px;background:transparent;font-size:21px;color:#8d6e64}
.segmented{display:flex;background:#eaf0e8;padding:4px;border-radius:8px;gap:4px}.segmented button{flex:1;background:transparent;color:#61766a;padding:8px}
.segmented button[aria-pressed=true]{background:white;box-shadow:0 1px 4px #173f2820;color:#245c40}
.field-grid{display:grid;grid-template-columns:1fr 1fr;gap:0 12px}
summary{cursor:pointer;color:#39664c;padding:12px 0;font-size:13px}details{border-top:1px solid #e1e7df;margin-top:16px}
.text-button{padding:6px 0;background:transparent;color:#6b7c6e;font-size:12px}
.panel-footer{padding:16px 24px;background:#fff;border-top:1px solid #dce5da;box-shadow:0 -5px 18px #173f2808}
.actions{display:flex;gap:8px;margin-top:10px}.primary{flex:1;background:#2d6649;color:#fff;font-weight:600}.primary:hover{background:#23543b}.secondary{background:#edf2eb;color:#526956}
progress{width:100%;height:7px;accent-color:#337153}.progress-heading{font-size:12px}.footnote{font-size:10px;text-align:center;margin-top:10px}.notice{font-size:12px;color:#99702d}[role=alert]{font-size:12px;color:#ac3f2d}
.map{flex:1;min-width:0}.goal-marker{border-radius:50%;background:#2d6649;color:white;text-align:center;line-height:28px;font-weight:bold;border:2px solid white;box-shadow:0 2px 8px #102c3b44}
@media(max-width:700px){aside{width:300px}.panel-header,.panel-footer{padding:14px 16px}.panel-content{padding:0 16px}.field-grid{gap:0 8px}}
.origin-marker{color:#202d32;background:#fff;border:2px solid #202d32;border-radius:50%;line-height:22px;text-align:center;box-shadow:0 2px 6px #0004}
</style>
