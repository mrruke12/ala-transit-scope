<script setup lang="ts">
import { ref, watch, onBeforeUnmount } from 'vue'
import { desktop } from '../wailsjs/go/models'
import { GetRoutes } from '../wailsjs/go/desktop/Bridge'
import { routeColors } from './routes-map'

const props = defineProps<{ result?: desktop.AnalysisResult; stale: boolean; origin?: desktop.Point; mapMode: 'add-target' | 'inspect' | 'route-origin' }>()
const emit = defineEmits<{
  choosing: [boolean]
  display: [desktop.RouteComparison[], 'optimistic' | 'pessimistic', boolean[]]
}>()
const trips = ref<desktop.RouteComparison[]>([])
const scenario = ref<'optimistic'|'pessimistic'>('optimistic')
const visible = ref<boolean[]>([])
const loading = ref(false)
const error = ref('')
const selecting = ref(false)
let revision = 0
function display() { emit('display', trips.value, scenario.value, visible.value) }
async function restore() {
 const request = ++revision
 trips.value = []
 display()
 error.value = ''
 if (!props.origin || !props.result?.grid) { loading.value=false; return }
 loading.value = true
 try {
  const response = await GetRoutes(desktop.RoutesRequest.createFrom({
   analysisId: props.result.status.id, origin: props.origin,
  }))
  if (request !== revision) return
  trips.value = response
  visible.value = response.map(()=>true)
  display()
 } catch(e) { if(request===revision) error.value=String(e) }
 finally { if(request===revision) loading.value=false }
}
watch([()=>props.origin,()=>props.result],restore)
watch([scenario,visible],display,{deep:true})
watch(()=>props.result,()=>{ selecting.value=false;emit('choosing',false) })
onBeforeUnmount(()=>{ revision++;emit('display',[],'optimistic',[]) })
const minutes = (seconds:number) => (seconds/60).toFixed(1)
function choose() { selecting.value=!selecting.value;emit('choosing',selecting.value) }
</script>
<template>
 <section v-if="result?.grid" class="panel-section">
  <h2>Маршруты из точки</h2>
  <p v-if="stale" class="notice">Маршруты соответствуют предыдущему анализу.</p>
  <div class="route-origin-actions">
   <button type="button" :aria-pressed="mapMode === 'route-origin'" @click="choose">{{ mapMode === 'route-origin' ? 'Укажите точку на карте…' : origin ? 'Изменить начало на карте' : 'Выбрать начало на карте' }}</button>
   <button v-if="mapMode === 'route-origin'" type="button" class="cancel-origin" @click="emit('choosing',false)">Отмена</button>
  </div>
  <p v-if="mapMode === 'route-origin'" class="hint">Щёлкните по карте, чтобы построить маршруты из этой точки.</p>
  <p v-if="origin" class="hint">{{origin.lat.toFixed(5)}}, {{origin.lon.toFixed(5)}}</p>
  <p v-if="loading" aria-live="polite">Восстановление маршрутов…</p>
  <p v-if="error" role="alert">{{error}}</p>
  <label v-if="trips.length">Геометрия сценария
   <select v-model="scenario"><option value="optimistic">Оптимистичный</option><option value="pessimistic">Пессимистичный</option></select>
  </label>
  <article v-for="(comparison,i) in trips" :key="comparison.target.id || i" class="trip-card" :style="{borderLeftColor:routeColors[i]}">
   <label class="route-visibility"><input v-model="visible[i]" type="checkbox" />{{comparison.target.name || 'Цель '+(i+1)}}</label>
   <div class="scenario-times">
    <span>Оптимистично<br /><strong>{{comparison.optimistic.reachable ? minutes(comparison.optimistic.totalSeconds)+' мин' : 'Недостижимо'}}</strong></span>
    <span>Пессимистично<br /><strong>{{comparison.pessimistic.reachable ? minutes(comparison.pessimistic.totalSeconds)+' мин' : 'Недостижимо'}}</strong></span>
   </div>
   <template v-if="comparison[scenario].reachable">
    <p class="hint">Пешком {{minutes(comparison[scenario].walkSeconds)}} мин · в транспорте {{minutes(comparison[scenario].rideSeconds)}} мин · ожидание {{minutes(comparison[scenario].waitSeconds)}} мин</p>
    <p class="hint">Пересадок {{comparison[scenario].transfers}} · {{(comparison[scenario].meters/1000).toFixed(1)}} км</p>
    <details>
     <summary>Этапы поездки</summary>
     <ol class="trip-legs">
      <li v-for="(leg,j) in comparison[scenario].legs" :key="j">
       <strong>{{leg.kind === 'walk' ? 'Пешком' : leg.kind === 'wait' ? 'Ожидание' : 'Маршрут '+(leg.service?.name.ru || leg.service?.routeId || '')}}</strong>
       · {{minutes(leg.seconds)}} мин
       <p v-if="leg.fromStop || leg.toStop" class="hint">{{leg.fromStop?.name.ru || 'Исходная точка'}} → {{leg.toStop?.name.ru || 'Цель'}}</p>
      </li>
     </ol>
    </details>
   </template>
  </article>
  <p v-if="trips.length" class="hint">Линии маршрутов показаны на карте.</p>
 </section>
</template>
<style>
.trip-card{margin-top:12px;padding:10px 12px;border:1px solid #dce5dc;border-left-width:4px;border-radius:7px;background:white}
.route-visibility{display:flex;gap:8px;align-items:center;font-weight:600}.route-visibility input{width:auto}
.scenario-times{display:flex;gap:14px;font-size:11px;color:#61736a}.scenario-times strong{font-size:14px;color:#203b35}
.trip-legs{padding-left:18px;font-size:12px}.trip-legs li{margin-bottom:9px}
.route-origin-actions{display:flex;gap:7px}.route-origin-actions button[aria-pressed=true]{background:#e1efe5;color:#245c40}.route-origin-actions .cancel-origin{background:#edf2eb;color:#526956}
</style>
