import { auth } from '../firebase.ts';

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

const API_BASE_URL = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/$/, '');

async function send<T>(path: string, init: RequestInit, authenticated: boolean): Promise<T> {
  const url = `${API_BASE_URL}${path}`;
  const headers = new Headers(init.headers);
  if (init.body != null && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  let token: string | null = null;
  if (authenticated) {
    const user = auth.currentUser;
    if (!user) throw new ApiError(401, 'Sign in to connect to BoxBound.');
    token = await user.getIdToken();
    headers.set('Authorization', `Bearer ${token}`);
  }

  const request = () => fetch(url, { ...init, headers });
  let response: Response;
  try {
    response = await request();
    if (response.status === 401 && authenticated && auth.currentUser) {
      const refreshed = await auth.currentUser.getIdToken(true);
      if (refreshed !== token) {
        headers.set('Authorization', `Bearer ${refreshed}`);
        response = await request();
      }
    }
  } catch {
    throw new ApiError(0, 'Could not reach the BoxBound server. Check your connection and try again.');
  }

  if (!response.ok) {
    let message = `Request failed (${response.status}).`;
    try {
      const payload = (await response.json()) as { error?: unknown };
      if (typeof payload.error === 'string') message = payload.error;
    } catch {
      // Keep the HTTP status message if the server did not return JSON.
    }
    throw new ApiError(response.status, message);
  }
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

export function apiGet<T>(path: string, authenticated = true): Promise<T> {
  return send<T>(path, { method: 'GET' }, authenticated);
}

export function apiPost<T>(path: string, body: unknown, authenticated = true): Promise<T> {
  return send<T>(path, { method: 'POST', body: JSON.stringify(body) }, authenticated);
}

export function apiDelete<T = void>(path: string): Promise<T> {
  return send<T>(path, { method: 'DELETE' }, true);
}
