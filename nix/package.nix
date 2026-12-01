{
  lib,
  stdenv,
  buildGoModule,
  makeWrapper,
  wl-clipboard,
  xclip,
  version ? "dev",
}:

buildGoModule {
  pname = "sql-no-more";
  inherit version;

  src = lib.cleanSource ../.;

  # Updated by `nix run .#update-vendor-hash`.
  vendorHash = lib.strings.trim (builtins.readFile ./vendor-hash);

  # Only the application: ./cmd holds a benchmark tool.
  subPackages = [ "." ];

  # Pure Go. The database drivers need no C library.
  env.CGO_ENABLED = "0";

  ldflags = [
    "-s"
    "-w"
    "-X main.version=${version}"
  ];

  # Most of the tests need running databases.
  doCheck = false;

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    mv $out/bin/lazysql $out/bin/sql-no-more
  ''
  # The clipboard library shells out to wl-copy/wl-paste (Wayland) or xclip.
  + lib.optionalString stdenv.hostPlatform.isLinux ''
    wrapProgram $out/bin/sql-no-more \
      --prefix PATH : ${
        lib.makeBinPath [
          wl-clipboard
          xclip
        ]
      }
  '';

  meta = {
    description = "Terminal SQL client, a lazysql fork with a rewritten editor";
    homepage = "https://github.com/YushchenkoAndrew/sql-no-more";
    license = lib.licenses.mit;
    mainProgram = "sql-no-more";
    platforms = lib.platforms.unix;
  };
}
