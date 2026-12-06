import { initializeApp } from '@firebase/app';
import {
  getAuth,
  GoogleAuthProvider,
  linkWithPopup,
  signInAnonymously,
  signInWithPopup,
  signOut,
  type User,
} from '@firebase/auth';
import firebaseConfig from '../../firebase-applet-config.json';

const app = initializeApp({
  ...firebaseConfig,
  apiKey: import.meta.env.VITE_FIREBASE_API_KEY || firebaseConfig.apiKey,
  authDomain: import.meta.env.VITE_FIREBASE_AUTH_DOMAIN || firebaseConfig.authDomain,
  projectId: import.meta.env.VITE_FIREBASE_PROJECT_ID || firebaseConfig.projectId,
  appId: import.meta.env.VITE_FIREBASE_APP_ID || firebaseConfig.appId,
});

export const auth = getAuth(app);
const googleProvider = new GoogleAuthProvider();

export async function ensureAnonymousSession(): Promise<User> {
  if (auth.currentUser) return auth.currentUser;
  return (await signInAnonymously(auth)).user;
}

export async function signInWithGoogle(): Promise<User> {
  if (auth.currentUser?.isAnonymous) {
    try {
      return (await linkWithPopup(auth.currentUser, googleProvider)).user;
    } catch (error) {
      if (
        error instanceof Error &&
        'code' in error &&
        (error.code === 'auth/credential-already-in-use' || error.code === 'auth/account-exists-with-different-credential')
      ) {
        return (await signInWithPopup(auth, googleProvider)).user;
      }
      throw error;
    }
  }
  return (await signInWithPopup(auth, googleProvider)).user;
}

export async function signOutPlayer(): Promise<void> {
  await signOut(auth);
}
