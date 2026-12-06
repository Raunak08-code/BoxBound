# Authentication

The browser uses Firebase Authentication for anonymous guest identity and Google sign-in. It obtains the current Firebase ID token from the Auth SDK and attaches it to every protected Go request. The SDK refreshes tokens; if Go returns `401`, the shared API client forces one refresh and retries once.

Go initializes Firebase Admin using `FIREBASE_PROJECT_ID` and Application Default Credentials. Locally, set `GOOGLE_APPLICATION_CREDENTIALS` to a service-account file kept outside the repository. On Google Cloud, use the workload identity/service account attached to the runtime. Never commit a service-account key.

The auth middleware verifies the token signature, project audience, expiry, and revocation state. It places the verified Firebase UID, name, email, and admin claim in request context. Player ownership uses only the UID from this context. Display names may be changed as profile data but never determine ownership. The API currently has no administrative write routes.

## Firebase project setup

Enable Anonymous and Google sign-in providers in Firebase Authentication, and allow the browser origin in Firebase's authorized domains. The browser config in `firebase-applet-config.json` contains public client configuration only. Backend credentials are configured separately through ADC.
