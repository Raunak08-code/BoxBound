import type { Direction, GridCoord, LevelDefinition, LevelProgressRecord, MoveHistoryEntry, TileType } from '../../engine/types.ts';

export interface Player {
  id: string;
  displayName: string;
  createdAt: string;
}

export interface ProgressRecord {
  playerId?: string;
  levelId: number;
  unlocked: boolean;
  completed: boolean;
  verified?: boolean;
  bestMoves: number | null;
  bestPushes: number | null;
  bestTimeMs: number | null;
  stars: number;
  updatedAt?: string;
}

export interface SessionStateResponse {
  board: {
    levelId: number;
    width: number;
    height: number;
    tiles: TileType[][];
    player: GridCoord;
    boxes: GridCoord[];
    targets: GridCoord[];
    deadlockedBoxes: GridCoord[];
    facing: Direction;
    moves: number;
    pushes: number;
    moveSequence: Direction[];
    history: Array<Omit<MoveHistoryEntry, 'pushedBoxIndex'> & { pushedBoxIndex: number }>;
    completed: boolean;
  };
  action: 'idle' | 'move' | 'push' | 'bump' | 'undo' | 'reset';
  reachedTarget?: boolean;
  pushedBoxIndex?: number;
}

export interface SessionStartResponse extends SessionStateResponse {
  sessionId: number;
}

export interface CompletionResponse {
  verified: boolean;
  persisted: boolean;
  progress: ProgressRecord;
  replay: { valid: boolean; moves: number; pushes: number };
  elapsedMs: number;
  stars: number;
}

export interface LeaderboardRecord {
  id: string;
  playerId: string;
  username: string;
  levelId: number;
  bestMoves: number;
  bestPushes: number;
  bestTimeMs: number | null;
  updatedAt: string;
}

export interface LevelsResponse {
  count: number;
  levels: LevelDefinition[];
}

export type { Direction, LevelDefinition, LevelProgressRecord };
