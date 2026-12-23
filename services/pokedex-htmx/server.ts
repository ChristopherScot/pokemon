import formbody from '@fastify/formbody'
import Fastify, { LogController } from 'fastify'
import { collectDefaultMetrics, Counter, Histogram, register } from 'prom-client'

import { register as registerRoutes } from './routes.ts'
import { pokedexClient } from './client.ts'

// Preserve repeated form fields such as team=pikachu&team=onix.
const qs = (body: string): Record<string, string | string[]> => {
  const out: Record<string, string | string[]> = {}
  for (const [k, v] of new URLSearchParams(body)) {
    const seen = out[k]
    if (seen === undefined) out[k] = v
    else if (Array.isArray(seen)) seen.push(v)
    else out[k] = [seen, v]
  }
  return out
}

const port: number = Number(process.env.PORT || '3000')

// Match the Go API's log format so both services share Loki queries.
// CI supplies VERSION for the image.
const app = Fastify({
  logger: {
    level: process.env.LOG_LEVEL || 'info',
    base: {
      service: 'pokedex-htmx',
      team: 'me-myself-and-i',
      version: process.env.VERSION || 'dev',
    },
    timestamp: () => `,"time":"${new Date().toISOString()}"`,
    formatters: {
      level: (label: string) => ({ level: label.toUpperCase() }),
    },
    // Discard the empty startup messages from listenTextResolver.
    hooks: {
      logMethod(this: unknown, args: unknown[], method: (...a: unknown[]) => void) {
        if (args[0] === '') return
        return method.apply(this, args)
      },
    },
  },
  // Log each request once in onResponse, using the route pattern.
  logController: new LogController({ disableRequestLogging: true }),
})

collectDefaultMetrics()

const requests = new Counter({
  name: 'http_requests_total',
  help: 'Requests by route, method and status.',
  labelNames: ['route', 'method', 'status'],
})

const latency = new Histogram({
  name: 'http_request_duration_seconds',
  help: 'Request latency by route and method.',
  labelNames: ['route', 'method'],
})

// Read MIN_VERSION at startup. An empty value disables the version check.
export const floor = { minVersion: process.env.MIN_VERSION ?? '' }

// Allow an optional "v" prefix on either version.
function below(got: string, floor: string): boolean {
  const parts = (v: string) => v.replace(/^v/, '').split('.').map(Number)
  const a = parts(got)
  const b = parts(floor)
  if (a.length !== 3 || b.length !== 3 || [...a, ...b].some(Number.isNaN)) {
    return false // Allow versions we can't compare.
  }
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) return a[i] < b[i]
  }
  return false
}

// Return 410 to clients below the minimum version. Allow requests
// without a comparable version and exempt probes and metrics.
app.addHook('onRequest', (request, reply, done) => {
  const route = request.routeOptions?.url ?? 'other'
  if (!floor.minVersion || route === '/metrics' || route === '/healthz') {
    return done()
  }
  const got = request.headers['client-version']
  if (typeof got !== 'string' || !got || !below(got, floor.minVersion)) {
    return done()
  }
  request.log.warn({
    route,
    client: request.headers['client-name'] ?? 'unknown',
    client_version: got,
    min_version: floor.minVersion,
  }, 'refusing a client below the floor')
  reply.code(410).send({ message: 'this client is too old; reload or upgrade' })
})

// Use route patterns to keep IDs out of logs and limit the number of
// Prometheus series. Group unmatched requests under "other".
app.addHook('onResponse', (request, reply, done) => {
  const route = request.routeOptions?.url ?? 'other'

  // Exclude probes and scrapes from request metrics and logs.
  if (route !== '/metrics' && route !== '/healthz') {
    const seconds = reply.elapsedTime / 1000
    requests.inc({ route, method: request.method, status: reply.statusCode })
    latency.observe({ route, method: request.method }, seconds)
    request.log.info({
      method: request.method,
      route,
      status: reply.statusCode,
      // Keep fractional milliseconds for fast requests.
      duration_ms: reply.elapsedTime,
    }, 'request')
  }
  done()
})

app.get('/healthz', async (_request, reply) => reply.type('text/plain').send('ok\n'))

app.get('/metrics', async (_request, reply) =>
  reply.type(register.contentType).send(await register.metrics()))

// Use qs to keep every pick in a URL-encoded team submission.
app.register(formbody, { parser: (str) => qs(str) })

const client = pokedexClient()

registerRoutes(app, client)

// Let Fastify finish in-flight requests before exiting.
for (const sig of ['SIGTERM', 'SIGINT'] as const) {
  process.on(sig, async () => {
    app.log.info('shutting down')
    await app.close()
    process.exit(0)
  })
}

export { app }

async function start(): Promise<void> {
  try {
    // Log one startup line even when listening on several interfaces.
    await app.listen({ port, host: '0.0.0.0', listenTextResolver: () => '' })
    app.log.info({ addr: ':' + port }, 'started')
  } catch (err) {
    app.log.error({ err }, 'server stopped')
    process.exit(1)
  }
}

// Start only when invoked as the TypeScript source or the bundled server.
const entry = process.argv[1] ?? ''
if (entry.endsWith('server.ts') || entry.endsWith('server.js')) {
  await start()
}
