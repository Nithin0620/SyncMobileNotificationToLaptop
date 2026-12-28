# NotifySync (Android)

Minimal native Kotlin app (zero third-party dependencies, pure Android SDK).

## Setup
1. Open `~/Projects/notifysync/android` in **Android Studio** and let it sync/build to your phone (or run `./gradlew assembleDebug` if you have Gradle installed).
2. Start the laptop daemon (`~/Projects/notifysync/laptop/notifysync`) and copy the printed pairing token.
3. On your phone:
   - Paste the pairing token and tap **Save Token & Start**.
   - Tap **Grant Notification Access** and enable **NotifySync**.
   - (Optional) Exempt NotifySync from battery optimization in Android Settings so OEMs don't kill it in the background.
