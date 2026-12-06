import { type User } from '@firebase/auth';
import type { Direction, GameBoardState, LeaderboardEntry, LevelProgressRecord, PlayerSettings } from '../engine/types.ts';
import { apiDelete, apiGet, apiPost } from './api/client.ts';
import type {
  CompletionResponse,
  LeaderboardRecord,
  LevelsResponse,
  Player,
  ProgressRecord,
  SessionStartResponse,
  SessionStateResponse,
} from './api/types.ts';

const SETTINGS_STORAGE_KEY = 'boxbound_settings_v1';
const LAST_LEVEL_STORAGE_KEY = 'boxbound_last_level_v1';
const LEVEL_COUNT = 50;

export interface PlayerProgressStore {
  unlockedLevel: number;
  levels: Record<number, LevelProgressRecord>;
}

export interface SaveCompletionResult {
  progress: PlayerProgressStore;
  verifiedByServer: boolean;
  isNewBest: boolean;
  isNewBestTime: boolean;
  previousBest: number | null;
  previousBestTimeMs: number | null;
  verifiedMoves: number;
  elapsedMs: number;
}

export interface StartedSession {
  sessionId: number;
  board: GameBoardState;
}

export const DEFAULT_SETTINGS: PlayerSettings = {
  soundEnabled: true,
  musicEnabled: true,
  dpadLayout: 'split',
  showHints: true,
};

export function createInitialProgress(): PlayerProgressStore {
  const levels: Record<number, LevelProgressRecord> = {};
  for (let levelId = 1; levelId <= LEVEL_COUNT; levelId++) {
    levels[levelId] = {
      levelId,
      completed: false,
      bestMoves: null,
      bestTimeMs: null,
      completedAt: null,
    };
  }
  return { unlockedLevel: 1, levels };
}

export function countCompletedLevels(progress: PlayerProgressStore): number {
  return Object.values(progress.levels).filter((level) => level.completed).length;
}

export function loadSettings(): PlayerSettings {
  if (typeof window === 'undefined') return DEFAULT_SETTINGS;
  try {
    const parsed = JSON.parse(window.localStorage.getItem(SETTINGS_STORAGE_KEY) ?? '{}') as Partial<PlayerSettings>;
    return {
      soundEnabled: parsed.soundEnabled ?? DEFAULT_SETTINGS.soundEnabled,
      musicEnabled: parsed.musicEnabled ?? DEFAULT_SETTINGS.musicEnabled,
      dpadLayout: parsed.dpadLayout === 'compact' ? 'compact' : 'split',
      showHints: parsed.showHints ?? DEFAULT_SETTINGS.showHints,
    };
  } catch {
    return DEFAULT_SETTINGS;
  }
}

export function saveSettings(settings: PlayerSettings): void {
  try {
    window.localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(settings));
  } catch {
    // Settings are optional and can be reconfigured if browser storage is unavailable.
  }
}

export function loadLastPlayedLevel(): number {
  const saved = Number.parseInt(window.localStorage.getItem(LAST_LEVEL_STORAGE_KEY) ?? '1', 10);
  return Number.isInteger(saved) && saved >= 1 && saved <= LEVEL_COUNT ? saved : 1;
}

export function saveLastPlayedLevel(levelId: number): void {
  window.localStorage.setItem(LAST_LEVEL_STORAGE_KEY, String(levelId));
}

export function sanitizeUsername(raw: string | null | undefined): string {
  const clean = (raw ?? '').trim().replace(/\s+/g, ' ');
  return clean.length > 0 ? Array.from(clean).slice(0, 32).join('') : 'Keeper';
}

export async function loadLevels(): Promise<LevelsResponse['levels']> {
  const response = await apiGet<LevelsResponse>('/api/levels', false);
  return response.levels;
}

export async function syncPlayerWithBackend(user: User): Promise<{ progress: PlayerProgressStore; username: string; warning?: string }> {
	void user;
  let warning: string | undefined;
  try {
    await archiveLegacyLocalProgress();
  } catch {
    warning = 'Earlier browser progress is still saved on this device and could not be archived yet.';
  }
	const playerResponse = await apiGet<{ player: Player }>('/api/players/me');
  const progressResponse = await apiGet<{ progress: ProgressRecord[] }>('/api/progress');
  return {
    progress: mapProgress(progressResponse.progress),
    username: playerResponse.player.displayName,
    warning,
  };
}

export async function updatePlayerName(_user: User | null, newName: string): Promise<string> {
  const displayName = sanitizeUsername(newName);
  const response = await apiPost<{ player: Player }>('/api/players', { displayName });
  return response.player.displayName;
}

export async function startGameSession(_user: User | null, levelId: number): Promise<StartedSession> {
  const response = await apiPost<SessionStartResponse>('/api/sessions', { levelId });
  return { sessionId: response.sessionId, board: mapSessionState(response).board };
}

export async function sendSessionMove(
  _user: User | null,
  sessionId: number,
  expectedMoves: number,
  direction: Direction,
): Promise<GameBoardState> {
  const response = await apiPost<SessionStateResponse>(`/api/sessions/${sessionId}/move`, { direction, expectedMoves });
  return mapSessionState(response).board;
}

export async function undoSessionMove(_user: User | null, sessionId: number, expectedMoves: number): Promise<GameBoardState> {
  const response = await apiPost<SessionStateResponse>(`/api/sessions/${sessionId}/undo`, { expectedMoves });
  return mapSessionState(response).board;
}

export async function abandonSession(_user: User | null, sessionId: number | null): Promise<void> {
  if (sessionId == null) return;
  await apiPost<void>(`/api/sessions/${sessionId}/abandon`, {});
}

export async function saveLevelCompletion(params: {
  user: User | null;
  username: string;
  levelId: number;
  elapsedMs: number;
  currentProgress: PlayerProgressStore;
  sessionId: number | null;
}): Promise<SaveCompletionResult> {
  const { levelId, elapsedMs, currentProgress, sessionId } = params;
  if (sessionId == null) throw new Error('This game session is no longer available. Restart the level and try again.');

  const result = await apiPost<CompletionResponse>('/api/progress/complete', { sessionId, levelId });
  if (!result.verified || !result.persisted) throw new Error('The server could not verify this completion.');

  const previous = currentProgress.levels[levelId];
  const bestMoves = Math.min(previous?.bestMoves ?? result.progress.bestMoves ?? result.replay.moves, result.replay.moves);
  const bestTime = Math.min(previous?.bestTimeMs ?? result.progress.bestTimeMs ?? elapsedMs, result.progress.bestTimeMs ?? elapsedMs);
  const progress = {
    unlockedLevel: Math.min(LEVEL_COUNT, Math.max(currentProgress.unlockedLevel, levelId < LEVEL_COUNT ? levelId + 1 : LEVEL_COUNT)),
    levels: {
      ...currentProgress.levels,
      [levelId]: {
        levelId,
        completed: true,
        bestMoves,
        bestTimeMs: bestTime,
        completedAt: new Date().toISOString(),
      },
    },
  };

  return {
    progress,
    verifiedByServer: true,
    isNewBest: previous?.bestMoves == null || result.replay.moves < previous.bestMoves,
    isNewBestTime: previous?.bestTimeMs == null || elapsedMs < previous.bestTimeMs,
    previousBest: previous?.bestMoves ?? null,
    previousBestTimeMs: previous?.bestTimeMs ?? null,
    verifiedMoves: result.replay.moves,
    elapsedMs,
  };
}

export async function fetchLeaderboard(levelId: number): Promise<LeaderboardEntry[]> {
  const response = await apiGet<{ entries: LeaderboardRecord[] }>(`/api/leaderboard?levelId=${levelId}&limit=20`, false);
  return response.entries.map((entry) => ({
    id: entry.id,
    playerId: entry.playerId,
    username: entry.username,
    levelId: entry.levelId,
    bestMoves: entry.bestMoves,
    bestTimeMs: entry.bestTimeMs,
    updatedAt: entry.updatedAt,
  }));
}

export async function resetAllProgress(_user: User | null): Promise<PlayerProgressStore> {
  await apiDelete('/api/progress');
  return createInitialProgress();
}

function mapProgress(records: ProgressRecord[]): PlayerProgressStore {
  const progress = createInitialProgress();
  for (const record of records) {
    if (record.levelId < 1 || record.levelId > LEVEL_COUNT) continue;
    progress.levels[record.levelId] = {
      levelId: record.levelId,
      completed: record.completed && record.verified !== false,
      bestMoves: record.bestMoves,
      bestTimeMs: record.bestTimeMs,
      completedAt: record.completed ? record.updatedAt ?? null : null,
    };
    if (record.unlocked) progress.unlockedLevel = Math.max(progress.unlockedLevel, record.levelId);
  }
  return progress;
}

function mapSessionState(response: SessionStateResponse): { board: GameBoardState } {
  const board = response.board;
  return {
    board: {
      ...board,
      history: board.history.map((item) => ({
        ...item,
        pushedBoxIndex: item.pushedBoxIndex < 0 ? null : item.pushedBoxIndex,
      })),
      lastAction: {
        type: response.action,
        direction: board.facing,
        pushedBoxIndex: response.pushedBoxIndex == null || response.pushedBoxIndex < 0 ? null : response.pushedBoxIndex,
        reachedTarget: response.reachedTarget ?? false,
        timestamp: Date.now(),
      },
    },
  };
}

async function archiveLegacyLocalProgress(): Promise<void> {
  if (typeof window === 'undefined') return;
  const key = 'boxbound_progress_v1';
  const raw = window.localStorage.getItem(key);
  if (!raw) return;
  await apiPost<{ archived: boolean }>('/api/migrations/local-progress', { key, raw });
  window.localStorage.removeItem(key);
}
