<script setup lang="ts">
import { ref, watch, onBeforeUnmount } from 'vue'
import { desktop } from '../wailsjs/go/models'
import { GetAnalysisLayer } from '../wailsjs/go/desktop/Bridge'
import { AccessibilityLayer, type Plane } from './accessibility'
import { absoluteGradient, absoluteLegend, type ColorMode } from './accessibility-colors'
import { ClipboardSetText } from '../wailsjs/runtime/runtime'
import { exportAreas, compactAreas, type Ring } from './export-areas'

const props = defineProps<{ result?: desktop.AnalysisResult; overlay: AccessibilityLayer; stale: boolean; mapMode: 'add-target' | 'inspect' | 'route-origin' }>()
const emit = defineEmits<{ mode: ['add-target' | 'inspect' | 'route-origin']; preview: [Ring[]] }>()
const exportMin=ref(5), exportMax=ref(15), exportGap=ref(150), exportMessage=ref('')
const exportTolerance=ref(250), exportLimit=ref(2000)
async function copyAreas() {
 exportMessage.value=''
 try {
  const grid=props.result?.grid, plane=cached.get(String(target.value))?.[scenario.value==='optimistic'?0:1]
  if(!grid||!plane||loading.value) throw Error('Дождитесь загрузки слоя.')
  const rings=exportAreas(grid,plane.seconds,plane.reachable,exportMin.value,exportMax.value,exportGap.value)
  if(!rings.length) throw Error('В этом диапазоне нет зон.')
  const compact=compactAreas(rings,grid,exportTolerance.value,exportLimit.value)
  if(!await ClipboardSetText(compact.text)) throw Error('Не удалось скопировать в буфер обмена.')
  emit('preview',compact.rings)
  exportMessage.value=`Зон: ${rings.length} · вершин: ${compact.vertices} · символов: ${compact.text.length}. Превью — 5 секунд.`
 } catch(e) { exportMessage.value=String(e instanceof Error?e.message:e) }
}
const target = ref(-1)
const scenario = ref('optimistic')
const colorMode = ref<ColorMode>('absolute')
try {
 const saved=localStorage.getItem('almaty-accessibility-color-mode')
 if(saved==='relative'||saved==='absolute') colorMode.value=saved
} catch { /* Keep the default when browser storage is unavailable. */ }
const opacity = ref(.6)
const visible = ref(true)
const loading = ref(false)
const error = ref('')
const scale = ref<desktop.Scale>()
let version = 0
let cached = new Map<string, [Plane, Plane]>()
function show() {
 const result = props.result
 const planes = cached.get(String(target.value))
 props.overlay.setData(result?.grid ?? undefined, planes?.[scenario.value === 'optimistic' ? 0 : 1])
 scale.value = target.value === -1 ? result?.aggregateScale ?? undefined : result?.targetScales[target.value]
}
async function load() {
 const current = ++version
 const result = props.result
 error.value = ''
 props.overlay.setData()
 if (!result?.grid) { loading.value=false; return }
 if(cached.has(String(target.value))) { loading.value=false; show(); return }
 loading.value = true
 const goal = target.value
 const count = result.grid.width*result.grid.height
 try {
  const planes: [Plane, Plane] = [0,1].map(() => ({
    seconds:new Float64Array(count), scores:new Float32Array(count), reachable:new Uint8Array(count),
  })) as [Plane, Plane]
  for (let s=0;s<2;s++) {
   for(let offset=0;offset<count;) {
    const page = await GetAnalysisLayer(desktop.LayerRequest.createFrom({
      analysisId:result.status.id,targetIndex:goal,scenario:s ? 'pessimistic':'optimistic',offset,count:32768,
    }))
    if(current!==version) return
    if(page.offset!==offset || page.total!==count || !page.seconds.length ||
       page.scores.length!==page.seconds.length || page.reachable.length!==page.seconds.length) throw new Error('Invalid grid page')
    planes[s].seconds.set(page.seconds,offset)
    planes[s].scores.set(page.scores,offset)
    planes[s].reachable.set(page.reachable.map(v=>v?1:0),offset)
    offset += page.seconds.length
    await new Promise<void>(resolve=>requestAnimationFrame(()=>resolve()))
   }
  }
  cached.set(String(goal),planes)
  show()
 } catch(e) { if(current===version) error.value=String(e) }
 finally { if(current===version) loading.value=false }
}
watch(()=>props.result,()=>{ cached=new Map(); target.value=-1; void load() }, { immediate: true })
watch(target,()=>{ void load() })
watch(scenario,show)
watch(colorMode,mode=>{
 props.overlay.setColorMode(mode)
 try { localStorage.setItem('almaty-accessibility-color-mode',mode) } catch { /* Optional preference. */ }
},{immediate:true})
watch([opacity,visible],()=>props.overlay.setAppearance(opacity.value,visible.value))
onBeforeUnmount(()=>{ version++; props.overlay.setData() })
</script>
<template>
 <section v-if="result?.grid" class="panel-section accessibility-controls">
  <h2>Доступность</h2>
  <div class="export-areas">
   <h3>Экспорт зон</h3>
   <div class="field-grid">
    <label>От, мин<input v-model.number="exportMin" type="number" min="0" step="1" /></label>
    <label>До, мин<input v-model.number="exportMax" type="number" min="0" step="1" /></label>
   </div>
   <label>Объединять разрывы до, м<input v-model.number="exportGap" type="number" min="0" max="3000" step="50" /></label>
   <div class="field-grid">
    <label>Отклонение контура, м<input v-model.number="exportTolerance" type="number" min="0" step="50" /></label>
    <label>Лимит символов<input v-model.number="exportLimit" type="number" min="100" max="100000" step="100" /></label>
   </div>
   <p class="hint">Больше отклонение — меньше вершин. По умолчанию строка до 2000 символов.</p>
   <p class="hint">До 6 крупнейших зон выбранного слоя. Сглаживание — с точностью ячейки; отверстия заполняются.</p>
   <button class="export-button" type="button" :disabled="loading" @click="copyAreas">Копировать полигоны</button>
   <p v-if="exportMessage" class="hint" role="status">{{exportMessage}}</p>
  </div>
  <p v-if="stale" class="notice">Результат предыдущих параметров</p>
  <div class="map-modes" role="group" aria-label="Режим карты">
   <button type="button" :aria-pressed="mapMode === 'add-target'" @click="emit('mode','add-target')">Добавить цель</button>
   <button type="button" :aria-pressed="mapMode === 'inspect'" @click="emit('mode','inspect')">Просмотр</button>
   <button type="button" :aria-pressed="mapMode === 'route-origin'" @click="emit('mode','route-origin')">Начало маршрута</button>
  </div>
  <label>Цель для раскраски
   <select v-model="target"><option :value="-1">Все цели вместе</option><option v-for="(goal,i) in result.request.targets" :key="goal.id" :value="i">{{goal.name || 'Цель '+(i+1)}}</option></select>
  </label>
  <label>Шкала цветов
   <select v-model="colorMode">
    <option value="absolute">Время поездки, минуты</option>
    <option value="relative">Относительная оценка, 0–1</option>
   </select>
  </label>
  <label>Сценарий
   <select v-model="scenario"><option value="optimistic">Оптимистичный</option><option value="pessimistic">Пессимистичный</option></select>
  </label>
  <label><span>Прозрачность слоя</span><input v-model.number="opacity" type="range" min="0" max="1" step=".05" /></label>
  <label class="visibility"><input v-model="visible" type="checkbox" />Показать слой</label>

  <p v-if="loading" aria-live="polite">Загрузка карты доступности…</p>
  <p v-if="error" role="alert">{{error}}</p>
  <template v-if="colorMode === 'absolute'">
   <div class="color-legend" :style="{background:absoluteGradient}" role="img" aria-label="Время поездки: зелёный 0–15 минут, жёлтый 25, оранжевый 40, красный 55, фиолетовый 70 минут и больше"></div>
   <div class="absolute-legend-values">
    <span v-for="(stop,index) in absoluteLegend" :key="stop.label" :style="{left:stop.percent+'%'}" :class="{'legend-first':index===0,'legend-last':index===absoluteLegend.length-1}">{{stop.label}}</span>
   </div>
   <p class="hint">Время в пути, мин. Серый — недостижимо.</p>
  </template>
  <template v-else-if="scale?.available">
   <div class="color-legend"></div>
   <div class="legend-values"><span>{{(scale.minSeconds/60).toFixed(1)}} мин</span><span>{{(scale.maxSeconds/60).toFixed(1)}} мин</span></div>
   <p class="hint">Зелёный — быстрее, красный — дольше. Серый — недостижимо.</p>
  </template>
  <p v-if="!loading && !scale?.available" class="hint">Достижимых ячеек нет.</p>
  <p class="hint">Нажмите на ячейку в режиме просмотра для времени поездки. {{colorMode === 'absolute' ? 'Цвета соответствуют фиксированному времени поездки.' : 'Относительная оценка зависит от области анализа.'}}</p>
 </section>
</template>
<style>
.export-areas{padding:14px;margin:12px 0 18px;border:1px solid #ccdccc;border-radius:10px;background:#f0f5ee}.export-areas h3{font-size:14px;margin:0 0 8px}.export-areas .export-button{width:100%;background:#2d6649;color:white;font-weight:600}.export-areas .export-button:hover:not(:disabled){background:#23543b}
.color-legend{height:10px;border-radius:4px;background:linear-gradient(to right,rgb(45,232,65),rgb(215,232,65),rgb(215,73,65))}
.legend-values{display:flex;justify-content:space-between;font-size:11px;margin-top:5px}
.absolute-legend-values{position:relative;height:18px;margin-top:5px;font-size:11px}
.absolute-legend-values span{position:absolute;transform:translateX(-50%);white-space:nowrap}
.absolute-legend-values .legend-first{transform:none}.absolute-legend-values .legend-last{transform:translateX(-100%)}
.visibility{display:flex;align-items:center}.visibility input{width:auto}
</style>
