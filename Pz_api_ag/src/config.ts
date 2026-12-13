export class ConfigError extends Error {
  override name = 'ConfigError';
}

export interface Config {
  jwtSecret: string;
  jwtExpiresIn: string;
  useMocks: boolean;
  msUsuariosUrl: string | null;
  msSubastasUrl: string | null;
  msBilleteraUrl: string | null;
  msCatalogoUrl: string | null;
  msPostpujaUrl: string | null;
  msNotificacionesUrl: string | null;
  rabbitmqUrl: string | null;
  // Proveedor externo de tasas de cambio (ExchangeRate-API). Solo se usa con USE_MOCKS=false.
  exchangeApiUrl: string;
  port: number;
  corsOrigin: string;
}

const MIN_JWT_SECRET_LENGTH = 32;
const DEFAULT_EXCHANGE_API_URL = 'https://open.er-api.com';

// Contrato del equipo en docs/contrato/ de la raíz del repositorio. La ruta es relativa al
// archivo compilado: vale igual desde src/ (tsx) y desde dist/ (build y Docker).
export const SCHEMA_PATH = new URL('../../docs/contrato/schema.graphql', import.meta.url);

export function loadConfig(env: NodeJS.ProcessEnv): Config {
  const jwtSecret = env.JWT_SECRET;
  if (!jwtSecret) {
    throw new ConfigError('Falta la variable de entorno JWT_SECRET.');
  }
  if (jwtSecret.length < MIN_JWT_SECRET_LENGTH) {
    throw new ConfigError(`JWT_SECRET debe tener al menos ${MIN_JWT_SECRET_LENGTH} caracteres.`);
  }

  const useMocks = parseBoolean('USE_MOCKS', env.USE_MOCKS, false);
  const msUsuariosUrl = env.MS_USUARIOS_URL || null;
  const msSubastasUrl = env.MS_SUBASTAS_URL || null;
  const msBilleteraUrl = env.MS_BILLETERA_URL || null;
  const msCatalogoUrl = env.MS_CATALOGO_URL || null;
  const msPostpujaUrl = env.MS_POSTPUJA_URL || null;
  const msNotificacionesUrl = env.MS_NOTIFICACIONES_URL || null;
  const rabbitmqUrl = env.RABBITMQ_URL || null;
  if (!useMocks) {
    const required = {
      MS_USUARIOS_URL: msUsuariosUrl,
      MS_SUBASTAS_URL: msSubastasUrl,
      MS_BILLETERA_URL: msBilleteraUrl,
      MS_CATALOGO_URL: msCatalogoUrl,
      MS_POSTPUJA_URL: msPostpujaUrl,
      MS_NOTIFICACIONES_URL: msNotificacionesUrl,
      RABBITMQ_URL: rabbitmqUrl,
    };
    for (const [name, value] of Object.entries(required)) {
      if (!value) {
        throw new ConfigError(`Falta ${name} (obligatoria si USE_MOCKS=false).`);
      }
    }
  }

  return {
    jwtSecret,
    jwtExpiresIn: env.JWT_EXPIRES_IN || '24h',
    useMocks,
    msUsuariosUrl,
    msSubastasUrl,
    msBilleteraUrl,
    msCatalogoUrl,
    msPostpujaUrl,
    msNotificacionesUrl,
    rabbitmqUrl,
    exchangeApiUrl: parseHttpUrl('EXCHANGE_API_URL', env.EXCHANGE_API_URL, DEFAULT_EXCHANGE_API_URL),
    port: parsePort(env.PORT),
    corsOrigin: env.CORS_ORIGIN || 'http://localhost:5173',
  };
}

function parseBoolean(name: string, value: string | undefined, fallback: boolean): boolean {
  if (value === undefined || value === '') return fallback;
  if (value === 'true') return true;
  if (value === 'false') return false;
  throw new ConfigError(`${name} debe ser "true" o "false".`);
}

function parseHttpUrl(name: string, value: string | undefined, fallback: string): string {
  if (value === undefined || value === '') return fallback;
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    throw new ConfigError(`${name} no es una URL válida.`);
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') {
    throw new ConfigError(`${name} debe empezar por https:// o http://.`);
  }
  return value;
}

function parsePort(value: string | undefined): number {
  if (value === undefined || value === '') return 4000;
  const port = Number(value);
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    throw new ConfigError('PORT debe ser un número entero entre 1 y 65535.');
  }
  return port;
}
