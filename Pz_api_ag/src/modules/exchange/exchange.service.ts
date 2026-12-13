import type { ExchangeRate, ExchangeRateClient } from './exchange.client.js';

export interface ExchangeServiceOptions {
  // Cuánto se reutiliza una tasa antes de volver a pedirla. El proveedor la actualiza una vez al día.
  cacheMs?: number;
  // Tras un fallo, cuánto se espera antes de volver a intentar (mientras tanto se usa la última tasa).
  retryMs?: number;
  now?: () => number;
}

const DEFAULT_CACHE_MS = 10 * 60 * 1000;
const DEFAULT_RETRY_MS = 60 * 1000;

// Convierte precios de COP a USD con la tasa del proveedor externo.
// Un fallo del proveedor nunca rompe una consulta de subastas: se usa la última tasa conocida
// y, si nunca hubo una, el precio en dólares queda en null.
export class ExchangeService {
  private readonly cacheMs: number;
  private readonly retryMs: number;
  private readonly now: () => number;
  private lastRate: ExchangeRate | null = null;
  // Hasta cuándo no se vuelve a llamar al proveedor (por caché vigente o por un fallo reciente).
  private nextFetchAt = 0;
  // Si llegan muchas consultas a la vez, todas esperan la misma llamada al proveedor.
  private inFlight: Promise<ExchangeRate | null> | null = null;

  constructor(
    private readonly client: ExchangeRateClient,
    options: ExchangeServiceOptions = {},
  ) {
    this.cacheMs = options.cacheMs ?? DEFAULT_CACHE_MS;
    this.retryMs = options.retryMs ?? DEFAULT_RETRY_MS;
    this.now = options.now ?? Date.now;
  }

  /** Tasa COP → USD vigente, la última conocida si el proveedor falla, o null si nunca respondió. */
  async getCopToUsd(): Promise<ExchangeRate | null> {
    if (this.now() < this.nextFetchAt) return this.lastRate;
    this.inFlight ??= this.refresh().finally(() => {
      this.inFlight = null;
    });
    return this.inFlight;
  }

  /** Precio en dólares, redondeado a centavos, o null si no hay tasa. */
  async copToUsd(amountCop: number): Promise<number | null> {
    const rate = await this.getCopToUsd();
    return rate === null ? null : Math.round(amountCop * rate.rate * 100) / 100;
  }

  private async refresh(): Promise<ExchangeRate | null> {
    try {
      this.lastRate = await this.client.getRate('COP', 'USD');
      this.nextFetchAt = this.now() + this.cacheMs;
    } catch (error) {
      this.nextFetchAt = this.now() + this.retryMs;
      const fallback = this.lastRate === null ? 'sin tasa previa' : `se usa la tasa de ${this.lastRate.updatedAt}`;
      console.warn(`[gateway] tasas de cambio no disponibles (${describe(error)}); ${fallback}`);
    }
    return this.lastRate;
  }
}

function describe(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
