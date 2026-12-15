fn main() {
    // The app's own commands: notify, which the page Collie serves may call
    // (notify.rs), and the ones its own page to choose a WSL distribution
    // calls (capabilities/setup.json, Windows).
    let manifest = tauri_build::AppManifest::new().commands(&["notify", "distros", "use_distro", "create_distro"]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest)).expect("failed to run the Tauri build script")
}
