/**
 * @license
 * SPDX-License-Identifier: Apache-2.0
 */

import { useCallback, useEffect, useRef, useState } from 'react';
import { onAuthStateChanged, type User } from '@firebase/auth';
import { soundEngine } from './audio/soundEngine.ts';
import { ErrorBoundary } from './components/ErrorBoundary.tsx';
import { GameplayScreen } from './components/GameplayScreen.tsx';
import { HowToPlayScreen } from './components/HowToPlayScreen.tsx';
import { LeaderboardScreen } from './components/LeaderboardScreen.tsx';
import { LevelSelectScreen } from './components/LevelSelectScreen.tsx';
import { MainMenuScreen } from './components/MainMenuScreen.tsx';
import { SettingsScreen } from './components/SettingsScreen.tsx';
import type { Direction, GameBoardState, GameScreen, LevelDefinition, PlayerSettings } from './engine/types.ts';
import { auth, ensureAnonymousSession, signInWithGoogle, signOutPlayer } from './services/firebase.ts';
import {
  abandonSession,
  countCompletedLevels,
  createInitialProgress,
  loadLastPlayedLevel,
  loadLevels,
  loadSettings,
  PlayerProgressStore,
  resetAllProgress,
  saveLastPlayedLevel,
  saveLevelCompletion,
  SaveCompletionResult,
  saveSettings,
  sendSessionMove,
  startGameSession,
  syncPlayerWithBackend,
  undoSessionMove,
  updatePlayerName,
} from './services/progressService.ts';

type PendingAction = { type: 'move'; direction: Direction } | { type: 'undo' };

function messageFromError(error: unknown): string {
  return error instanceof Error ? error.message : 'Something went wrong while contacting BoxBound.';
}

function BoxboundApp() {
  const [screen, setScreen] = useState<GameScreen>('MAIN_MENU');
  const [user, setUser] = useState<User | null>(null);
  const [authBusy, setAuthBusy] = useState(true);
  const [username, setUsername] = useState('Keeper');
  const [progress, setProgress] = useState<PlayerProgressStore>(() => createInitialProgress());
  const [settings, setSettings] = useState<PlayerSettings>(() => loadSettings());
  const [levels, setLevels] = useState<LevelDefinition[]>([]);
  const [currentLevelId, setCurrentLevelId] = useState(() => loadLastPlayedLevel());
  const [board, setBoard] = useState<GameBoardState | null>(null);
  const [isPaused, setIsPaused] = useState(false);
  const [elapsedMs, setElapsedMs] = useState(0);
  const [leaderboardLevelId, setLeaderboardLevelId] = useState(1);
  const [completionResult, setCompletionResult] = useState<SaveCompletionResult | null>(null);
  const [completionError, setCompletionError] = useState<string | null>(null);
  const [savingCompletion, setSavingCompletion] = useState(false);
  const [apiError, setApiError] = useState<string | null>(null);

  const boardRef = useRef<GameBoardState | null>(null);
  const sessionIdRef = useRef<number | null>(null);
  const completionHandledRef = useRef(false);
  const anonymousSignInRef = useRef(false);
  const pendingActionsRef = useRef<PendingAction[]>([]);
  const processingActionsRef = useRef(false);
  const accumulatedMsRef = useRef(0);
  const segmentStartRef = useRef<number | null>(null);

  const publishBoard = useCallback((next: GameBoardState | null) => {
    boardRef.current = next;
    setBoard(next);
  }, []);

  const resetTimer = useCallback(() => {
    accumulatedMsRef.current = 0;
    segmentStartRef.current = performance.now();
    setElapsedMs(0);
  }, []);

  const getCurrentElapsedMs = useCallback((): number => {
    return segmentStartRef.current === null
      ? accumulatedMsRef.current
      : accumulatedMsRef.current + performance.now() - segmentStartRef.current;
  }, []);

  useEffect(() => {
    let active = true;
    void loadLevels()
      .then((serverLevels) => {
        if (active) setLevels(serverLevels);
      })
      .catch((error) => {
        if (active) setApiError(messageFromError(error));
      });
    return () => {
      active = false;
    };
  }, []);

  useEffect(() => {
    const unsubscribe = onAuthStateChanged(auth, (nextUser) => {
      if (!nextUser) {
        setUser(null);
        setProgress(createInitialProgress());
        if (!anonymousSignInRef.current) {
          anonymousSignInRef.current = true;
          void ensureAnonymousSession()
            .catch((error) => setApiError(messageFromError(error)))
            .finally(() => {
              anonymousSignInRef.current = false;
              setAuthBusy(false);
            });
        }
        return;
      }

      setUser(nextUser);
      setAuthBusy(false);
      setApiError(null);
      setProgress(createInitialProgress());
      void syncPlayerWithBackend(nextUser)
        .then((synced) => {
          setProgress(synced.progress);
          setUsername(synced.username);
          setApiError(synced.warning ?? null);
        })
        .catch((error) => setApiError(messageFromError(error)));
    });
    return () => unsubscribe();
  }, []);

  useEffect(() => {
    soundEngine.setPreferences(settings.soundEnabled, settings.musicEnabled);
    const unlockAudio = () => soundEngine.unlock();
    window.addEventListener('pointerdown', unlockAudio, { once: true });
    window.addEventListener('keydown', unlockAudio, { once: true });
    return () => {
      window.removeEventListener('pointerdown', unlockAudio);
      window.removeEventListener('keydown', unlockAudio);
      soundEngine.stopMusic();
    };
  }, []);

  useEffect(() => {
    const active = screen === 'PLAYING' && !isPaused && !board?.completed;
    if (!active) {
      if (segmentStartRef.current !== null) {
        accumulatedMsRef.current += performance.now() - segmentStartRef.current;
        segmentStartRef.current = null;
        setElapsedMs(Math.round(accumulatedMsRef.current));
      }
      return;
    }
    if (segmentStartRef.current === null) segmentStartRef.current = performance.now();
    const timer = window.setInterval(() => {
      if (segmentStartRef.current !== null) {
        setElapsedMs(Math.round(accumulatedMsRef.current + performance.now() - segmentStartRef.current));
      }
    }, 100);
    return () => window.clearInterval(timer);
  }, [screen, isPaused, board?.completed]);

  const handleUpdateSettings = useCallback((next: PlayerSettings) => {
    soundEngine.playClick();
    setSettings(next);
    saveSettings(next);
    soundEngine.setPreferences(next.soundEnabled, next.musicEnabled);
  }, []);

  const persistCompletion = useCallback(async (levelId: number) => {
    const sessionId = sessionIdRef.current;
    if (sessionId === null) {
      setCompletionError('This session is unavailable. Restart the chamber to try again.');
      return;
    }
    setSavingCompletion(true);
    setCompletionError(null);
    try {
      const result = await saveLevelCompletion({
        user,
        username,
        levelId,
        elapsedMs: Math.max(100, Math.round(getCurrentElapsedMs())),
        currentProgress: progress,
        sessionId,
      });
      setProgress(result.progress);
      setCompletionResult(result);
      soundEngine.playLevelComplete();
    } catch (error) {
      setCompletionError(messageFromError(error));
    } finally {
      setSavingCompletion(false);
    }
  }, [getCurrentElapsedMs, progress, user, username]);

  const startLevel = useCallback(async (requestedLevelId: number) => {
    if (!user) {
      setApiError('Connecting your guest session. Try again in a moment.');
      return;
    }
    if (levels.length === 0) {
      setApiError('The level list is not available yet.');
      return;
    }
    const levelId = Math.min(levels.length, Math.max(1, requestedLevelId));
    try {
      setApiError(null);
      const previousSessionId = sessionIdRef.current;
      const started = await startGameSession(user, levelId);
      if (previousSessionId !== null) {
        void abandonSession(user, previousSessionId).catch(() => undefined);
      }
      sessionIdRef.current = started.sessionId;
      completionHandledRef.current = false;
      pendingActionsRef.current = [];
      setCompletionResult(null);
      setCompletionError(null);
      setSavingCompletion(false);
      setIsPaused(false);
      setCurrentLevelId(levelId);
      saveLastPlayedLevel(levelId);
      publishBoard(started.board);
      resetTimer();
      setScreen('PLAYING');
    } catch (error) {
      setApiError(messageFromError(error));
    }
  }, [levels, publishBoard, resetTimer, user]);

  const processActions = useCallback(async () => {
    if (processingActionsRef.current) return;
    processingActionsRef.current = true;
    try {
      while (pendingActionsRef.current.length > 0) {
        const action = pendingActionsRef.current.shift();
        const sessionId = sessionIdRef.current;
        if (!action || sessionId === null || isPaused) break;
        const currentBoard = boardRef.current;
        if (!currentBoard || currentBoard.completed) break;

        const nextBoard = action.type === 'move'
          ? await sendSessionMove(user, sessionId, currentBoard.moves, action.direction)
          : await undoSessionMove(user, sessionId, currentBoard.moves);
        publishBoard(nextBoard);

        if (action.type === 'undo') {
          soundEngine.playUndo();
        } else if (nextBoard.lastAction.type === 'move') {
          soundEngine.playMove();
        } else if (nextBoard.lastAction.type === 'push') {
          soundEngine.playPush(nextBoard.lastAction.reachedTarget);
        } else if (nextBoard.lastAction.type === 'bump') {
          soundEngine.playBump();
        }

        if (nextBoard.completed && !completionHandledRef.current) {
          completionHandledRef.current = true;
          accumulatedMsRef.current = Math.max(100, Math.round(getCurrentElapsedMs()));
          segmentStartRef.current = null;
          setElapsedMs(accumulatedMsRef.current);
          void persistCompletion(nextBoard.levelId);
          break;
        }
      }
    } catch (error) {
      pendingActionsRef.current = [];
      setApiError(messageFromError(error));
    } finally {
      processingActionsRef.current = false;
    }
  }, [getCurrentElapsedMs, isPaused, persistCompletion, publishBoard, user]);

  const handleMove = useCallback((direction: Direction) => {
    if (isPaused || !boardRef.current || boardRef.current.completed) return;
    pendingActionsRef.current.push({ type: 'move', direction });
    void processActions();
  }, [isPaused, processActions]);

  const handleUndo = useCallback(() => {
    if (isPaused || !boardRef.current || boardRef.current.completed || boardRef.current.history.length === 0) return;
    pendingActionsRef.current.push({ type: 'undo' });
    void processActions();
  }, [isPaused, processActions]);

  const handleRestart = useCallback(() => {
    soundEngine.playClick();
    void startLevel(currentLevelId);
  }, [currentLevelId, startLevel]);

  const handleNextLevel = useCallback(() => {
    soundEngine.playClick();
    if (currentLevelId < levels.length) void startLevel(currentLevelId + 1);
  }, [currentLevelId, levels.length, startLevel]);

  const handleSignIn = useCallback(async () => {
    soundEngine.playClick();
    setAuthBusy(true);
    try {
      await signInWithGoogle();
    } catch (error) {
      setApiError(messageFromError(error));
    } finally {
      setAuthBusy(false);
    }
  }, []);

  const handleSignOut = useCallback(async () => {
    soundEngine.playClick();
    setAuthBusy(true);
    try {
      await signOutPlayer();
    } catch (error) {
      setApiError(messageFromError(error));
    } finally {
      setAuthBusy(false);
    }
  }, []);

  const handleSaveUsername = useCallback(async (newName: string) => {
    soundEngine.playClick();
    try {
      const saved = await updatePlayerName(user, newName);
      setUsername(saved);
    } catch (error) {
      setApiError(messageFromError(error));
      throw error;
    }
  }, [user]);

  const handleResetProgress = useCallback(async () => {
    soundEngine.playClick();
    try {
      const fresh = await resetAllProgress(user);
      setProgress(fresh);
      setCurrentLevelId(1);
      saveLastPlayedLevel(1);
      completionHandledRef.current = false;
      setCompletionResult(null);
      publishBoard(null);
    } catch (error) {
      setApiError(messageFromError(error));
      throw error;
    }
  }, [publishBoard, user]);

  const leaveGame = useCallback((nextScreen: GameScreen) => {
    if (sessionIdRef.current !== null) {
      void abandonSession(user, sessionIdRef.current).catch(() => undefined);
      sessionIdRef.current = null;
    }
    pendingActionsRef.current = [];
    setIsPaused(false);
    setScreen(nextScreen);
  }, [user]);

  const activeLevel = levels.find((level) => level.id === currentLevelId);
  const completedCount = countCompletedLevels(progress);
  const continueLevelId = Math.min(Math.max(1, loadLastPlayedLevel()), progress.unlockedLevel);

  return (
    <div className="w-screen h-screen overflow-hidden bg-[#0F172A]">
      {apiError && (
        <div className="fixed top-3 left-1/2 -translate-x-1/2 z-[100] max-w-xl w-[calc(100%-2rem)] rounded-lg border border-rose-400/40 bg-slate-950/95 px-4 py-3 text-sm text-rose-200 shadow-xl">
          <div className="flex items-start justify-between gap-3">
            <span>{apiError}</span>
            <button type="button" aria-label="Dismiss error" onClick={() => setApiError(null)} className="text-rose-100">×</button>
          </div>
        </div>
      )}

      {screen === 'MAIN_MENU' && (
        <MainMenuScreen
          user={user}
          username={username}
          unlockedLevel={progress.unlockedLevel}
          completedCount={completedCount}
          totalLevels={levels.length}
          continueLevelId={continueLevelId}
          authBusy={authBusy}
          onPlayNew={() => { soundEngine.playClick(); void startLevel(1); }}
          onContinue={() => { soundEngine.playClick(); void startLevel(continueLevelId); }}
          onOpenLevels={() => { soundEngine.playClick(); setScreen('LEVEL_SELECT'); }}
          onOpenLeaderboard={() => {
            soundEngine.playClick();
            setLeaderboardLevelId(continueLevelId);
            setScreen('LEADERBOARD');
          }}
          onOpenHowToPlay={() => { soundEngine.playClick(); setScreen('HOW_TO_PLAY'); }}
          onOpenSettings={() => { soundEngine.playClick(); setScreen('SETTINGS'); }}
          onSignIn={() => void handleSignIn()}
          onSignOut={() => void handleSignOut()}
        />
      )}

      {screen === 'LEVEL_SELECT' && (
        <LevelSelectScreen
          levels={levels}
          progress={progress}
          onSelectLevel={(id) => { soundEngine.playClick(); void startLevel(id); }}
          onBack={() => { soundEngine.playClick(); setScreen('MAIN_MENU'); }}
        />
      )}

      {screen === 'PLAYING' && board && activeLevel && (
        <GameplayScreen
          totalLevels={levels.length}
          level={activeLevel}
          board={board}
          elapsedMs={elapsedMs}
          bestMoves={progress.levels[activeLevel.id]?.bestMoves ?? null}
          bestTimeMs={progress.levels[activeLevel.id]?.bestTimeMs ?? null}
          settings={settings}
          isPaused={isPaused}
          completionResult={completionResult}
          completionError={completionError}
          savingCompletion={savingCompletion}
          onRetryCompletion={() => void persistCompletion(currentLevelId)}
          onMove={handleMove}
          onUndo={handleUndo}
          onRestart={handleRestart}
          onTogglePause={() => { soundEngine.playClick(); setIsPaused((paused) => !paused); }}
          onToggleSound={() => handleUpdateSettings({ ...settings, soundEnabled: !settings.soundEnabled })}
          onToggleMusic={() => handleUpdateSettings({ ...settings, musicEnabled: !settings.musicEnabled })}
          onNextLevel={handleNextLevel}
          onExitToMenu={() => { soundEngine.playClick(); leaveGame('MAIN_MENU'); }}
          onExitToLevels={() => { soundEngine.playClick(); leaveGame('LEVEL_SELECT'); }}
          onOpenLeaderboard={(levelId) => {
            soundEngine.playClick();
            setLeaderboardLevelId(levelId);
            leaveGame('LEADERBOARD');
          }}
        />
      )}

      {screen === 'HOW_TO_PLAY' && (
        <HowToPlayScreen
          onBack={() => { soundEngine.playClick(); setScreen('MAIN_MENU'); }}
          onStartPlaying={() => { soundEngine.playClick(); void startLevel(continueLevelId); }}
        />
      )}

      {screen === 'SETTINGS' && (
        <SettingsScreen
          user={user}
          username={username}
          settings={settings}
          authBusy={authBusy}
          onUpdateSettings={handleUpdateSettings}
          onSaveUsername={handleSaveUsername}
          onResetProgress={handleResetProgress}
          onSignIn={() => void handleSignIn()}
          onSignOut={() => void handleSignOut()}
          onBack={() => { soundEngine.playClick(); setScreen('MAIN_MENU'); }}
        />
      )}

      {screen === 'LEADERBOARD' && (
        <LeaderboardScreen
          levels={levels}
          initialLevelId={leaderboardLevelId}
          currentUserId={user?.uid}
          onPlayLevel={(levelId) => {
            soundEngine.playClick();
            if (levelId <= progress.unlockedLevel) void startLevel(levelId);
            else setScreen('LEVEL_SELECT');
          }}
          onBack={() => { soundEngine.playClick(); setScreen('MAIN_MENU'); }}
        />
      )}
    </div>
  );
}

export default function App() {
  return (
    <ErrorBoundary>
      <BoxboundApp />
    </ErrorBoundary>
  );
}
