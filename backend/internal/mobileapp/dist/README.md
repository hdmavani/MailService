The signed Android app goes here and is embedded in the maild binary, so the
dashboard can offer it for download (Settings → Mobile app, and the sign-in
page).

    ANDROID_APK=path/to/app-release.apk scripts/build.sh

copies the APK here as `MailService.apk`, with its version in `android.json`,
before building maild. Release builds do this when the repository has the
signing secrets (see mobile/README.md). Everything here except this file is
ignored by git; without an APK, maild builds and runs as before and the
dashboard says the app isn't included.
