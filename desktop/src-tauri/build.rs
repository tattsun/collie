fn main() {
    // The app's own command, which the page Collie serves may call (notify.rs).
    let manifest = tauri_build::AppManifest::new().commands(&["notify"]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest)).expect("failed to run the Tauri build script")
}
