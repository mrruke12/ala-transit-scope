import {
  GetAnalysisLayer, GetConfig, GetMetadata, UpdateConfig,
} from '../wailsjs/go/desktop/Bridge'
import { desktop } from '../wailsjs/go/models'
import { EventsOn, LogError, LogInfo, Quit } from '../wailsjs/runtime/runtime'

const delay = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms))

function required<T>(value: T | undefined | null | false, description: string): T {
  if (value === undefined || value === null || value === false) throw new Error(description)
  return value
}

async function waitFor<T>(check: () => T | undefined | false | Promise<T | undefined | false>, description: string): Promise<T> {
  const deadline = performance.now() + 15_000
  while (performance.now() < deadline) {
    const value = await check()
    if (value !== undefined && value !== false) return value
    await delay(20)
  }
  const errors = [...document.querySelectorAll('[role=alert]')].map(element => element.textContent).join('; ')
  throw new Error('Timeout: ' + description + (errors ? ' (' + errors + ')' : ''))
}

function element<T extends HTMLElement>(id: string): T {
  return required(document.getElementById(id) as T | null, 'Missing element ' + id)
}

function jobState(): string | undefined {
  return document.getElementById('job-status')?.dataset.state
}

export async function runDesktopSmoke() {
  const events: Array<{ name: string, status: desktop.JobStatus }> = []
  const subscriptions = ['started', 'progress', 'completed', 'cancelled', 'failed'].map(name =>
    EventsOn('analysis.' + name, (status: desktop.JobStatus) => events.push({ name, status })))
  try {
    const meta = await waitFor(async () => {
      const value = await GetMetadata()
      if (value.state === 'failed') throw new Error(value.error)
      return value.state === 'ready' ? value : undefined
    }, 'real dataset')
    required(meta.routes > 0 && meta.stops > 0 && meta.directions > 0, 'Incomplete dataset')
    const config = await GetConfig()
    await UpdateConfig(desktop.Config.createFrom({ ...config.settings, workers: 1 }))

    await waitFor(() => {
      const button = document.querySelector<HTMLButtonElement>('#start-analysis')
      return button && !button.disabled ? button : undefined
    }, 'Vue form enabled')
    element<HTMLButtonElement>('start-analysis').click()
    await waitFor(() => document.getElementById('result-grid') ?? undefined, 'real analysis result in Vue')
    const id = required(element('job-status').dataset.id, 'Missing analysis ID')
    for (const name of ['started', 'progress', 'completed']) {
      required(events.some(event => event.name === name && event.status.id === id), 'Missing event ' + name)
    }
    element<HTMLButtonElement>('fetch-layer').click()
    const vuePage = await waitFor(() => document.getElementById('layer-page') ?? undefined, 'result page in Vue')
    required(Number(vuePage.dataset.count) === 32768, 'Wrong Vue page size')

    const before = performance.now()
    const page = await GetAnalysisLayer(desktop.LayerRequest.createFrom({
      analysisId: id, targetIndex: 0, scenario: 'pessimistic', offset: 0, count: 32768,
    }))
    const milliseconds = performance.now() - before
    required(page.seconds.length === 32768 && page.seconds.every(Number.isFinite) &&
      page.scores.every(Number.isFinite) && page.reachable.every(value => typeof value === 'boolean'), 'Invalid JSON page')
    const last = await GetAnalysisLayer(desktop.LayerRequest.createFrom({
      analysisId: id, targetIndex: 0, scenario: 'pessimistic', offset: page.total - 3, count: 100,
    }))
    required(last.offset === page.total - 3 && last.seconds.length === 3, 'Invalid last page')
    element<HTMLButtonElement>('get-routes').click()
    const routeOutput = await waitFor(() => document.getElementById('route-result') ?? undefined, 'routes in Vue')
    required(routeOutput.dataset.count === '1', 'Wrong route count')
    element<HTMLButtonElement>('release-analysis').click()
    await waitFor(() => !document.getElementById('job-status'), 'released result')

    const step = element<HTMLInputElement>('cell-size')
    step.value = '100'
    step.dispatchEvent(new Event('input', { bubbles: true }))
    element<HTMLButtonElement>('start-analysis').click()
    await waitFor(() => jobState() === 'running', 'cancellable analysis running')
    const cancelledId = element('job-status').dataset.id
    element<HTMLButtonElement>('cancel-analysis').click()
    await waitFor(() => jobState() === 'cancelled', 'cancelled analysis in Vue')
    required(events.some(event => event.name === 'cancelled' && event.status.id === cancelledId), 'Missing cancellation event')

    element<HTMLButtonElement>('start-analysis').click()
    await waitFor(() => jobState() === 'running', 'active work at shutdown')
    LogInfo('DESKTOP_SMOKE_PASS ' + JSON.stringify({
      routes: meta.routes, stops: meta.stops, cells: page.total, count: page.seconds.length,
      bytes: new TextEncoder().encode(JSON.stringify(page)).length, milliseconds,
      cancelled: true, quitDuringAnalysis: true,
    }))
  } catch (error) {
    LogError('DESKTOP_SMOKE_FAIL ' + (error instanceof Error ? error.stack ?? error.message : String(error)))
  } finally {
    for (const unsubscribe of subscriptions) unsubscribe()
    Quit()
  }
}
