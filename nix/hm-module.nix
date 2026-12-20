self:
{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.programs.hey;

  # Values land unquoted in a kitty.conf launch line, so no whitespace.
  word = lib.types.nullOr (lib.types.strMatching "[^[:space:]]+");

  env = lib.filterAttrs (_: v: v != null) {
    HEY_URL = cfg.url;
    HEY_MODEL = cfg.model;
    HEY_API_KEY_FILE = cfg.apiKeyFile;
    HEY_NOTES_DIR = cfg.notes.dir;
    HEY_NOTES_SECTION = if cfg.notes.dir == null then null else cfg.notes.section;
    HEY_SHOW_MODEL = if cfg.showModel then "1" else null;
    HEY_REDACT = if cfg.redact then "1" else "0";
    HEY_ONESHOT = if cfg.oneshot then "1" else null;
    HEY_MARKDOWN = if cfg.markdown then "1" else "0";
  };

  # The chat window: a vertical split beside the shell by default, so the user
  # can try a suggested command on the other side while the chat stays open,
  # and --hold keeps the answer on screen after hey exits. Overlay is the old
  # behaviour (covers the terminal, gone on exit: no use of the shell while it
  # is open, and trying the advice loses the answer).
  launch = lib.concatStringsSep " " (
    [ "launch" ]
    ++ (
      if cfg.kitty.type == "split" then
        [
          "--type=window"
          "--location=vsplit"
          "--hold"
        ]
      else
        [ "--type=overlay" ]
    )
    ++ [ "--stdin-source=@last_cmd_output" ]
    ++ lib.mapAttrsToList (k: v: "--env=${k}=${v}") env
    ++ [
      (lib.getExe cfg.package)
      "--window=@active-kitty-window-id"
    ]
  );
in
{
  options.programs.hey = {
    enable = lib.mkEnableOption "hey, a read-only terminal LLM assistant";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "hey.packages.\${system}.default";
      description = "The hey package to use.";
    };

    url = lib.mkOption {
      type = lib.types.nullOr (
        lib.types.strMatching "https?://[^[:space:]/]+/[^[:space:]]+"
        // {
          description = "full http(s) URL with a path, e.g. http://127.0.0.1:8080/v1/chat/completions";
        }
      );
      default = null;
      example = "http://127.0.0.1:8080/v1/chat/completions";
      description = ''
        The chat/completions endpoint (HEY_URL): a full URL with scheme and
        path, e.g. `http://arbiter.localhost/v1/chat/completions`. hey has no
        built-in default; with null, set HEY_URL yourself.
      '';
    };

    model = lib.mkOption {
      type = word;
      default = null;
      example = "auto";
      description = "Model or alias to request (HEY_MODEL). null uses hey's default, \"auto\".";
    };

    apiKeyFile = lib.mkOption {
      # A path string, not a Nix path: a Nix path would copy the key into the
      # world-readable store.
      type = word;
      default = null;
      example = "/run/secrets/hey-api-key";
      description = ''
        File holding a bearer token for the endpoint (HEY_API_KEY_FILE), for
        servers that need one. hey reads it at startup and sends
        `Authorization: Bearer <token>`. Give it as a string so the key stays
        out of the Nix store; keep it mode 600 (e.g. an sops-nix or agenix
        secret). null sends no token, which is right for a local Arbiter.
      '';
    };

    notes = {
      dir = lib.mkOption {
        type = word;
        default = null;
        example = lib.literalExpression ''"''${config.xdg.configHome}/man"'';
        description = ''
          Directory holding your own man pages (HEY_NOTES_DIR), with a
          man<section> subdirectory, e.g. ~/.config/man/manum. hey reads your
          page for the last command with `man -M <dir> -s <section>` and sends
          it before the system page; the model can also read notes pages with
          get_manpage. Works regardless of MANPATH. null turns notes off.
        '';
      };

      section = lib.mkOption {
        type = lib.types.strMatching "[A-Za-z0-9]+";
        default = "um";
        description = "Man section of your own pages (HEY_NOTES_SECTION).";
      };
    };

    showModel = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = ''
        After each answer, print a dim line naming the model that actually
        replied (HEY_SHOW_MODEL). Useful behind a router that may pick a
        different model than requested; "not reported by the server" is shown
        when the reply doesn't say.
      '';
    };

    redact = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = ''
        Mask secret-looking values (tokens, passwords, auth headers, private
        keys, credentials in URLs) in what is sent to the endpoint
        (HEY_REDACT). Pattern-based, so not a guarantee; turn off only if it
        hides something you need the model to see.
      '';
    };

    oneshot = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = ''
        Answer one question and exit, instead of staying at the `hey>` prompt
        for follow-ups (HEY_ONESHOT). The question comes from the command line
        or, when none is given, one line from the terminal. Useful as a plain
        one-shot command in scripts or a key binding.
      '';
    };

    markdown = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = ''
        Render the model's markdown (code blocks, inline code, bold, italic,
        lists, links) in the terminal as it streams (HEY_MARKDOWN). Turn off
        for plain output, e.g. when the answer is captured by a script.
      '';
    };

    enableZshIntegration = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "Source the zsh hook that records the last command, its exit status and cwd.";
    };

    kitty = {
      enable = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = ''
          Add the overlay key binding to kitty. Takes effect only when kitty is
          managed by home-manager (programs.kitty.enable).
        '';
      };

      key = lib.mkOption {
        type = lib.types.str;
        default = "ctrl+shift+a";
        description = "kitty key that opens hey on the last command's output.";
      };

      type = lib.mkOption {
        type = lib.types.enum [
          "split"
          "overlay"
        ];
        default = "split";
        description = ''
          How hey opens: "split" puts it in a pane beside the shell (kept open
          after it exits, via --hold, so the answer stays on screen and the
          shell can be used while the chat is open); "overlay" covers the
          window and disappears on exit.
        '';
      };
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    # For direct use (`hey ...` at the prompt, `make 2>&1 | hey why`), outside
    # the kitty binding, which passes these itself.
    home.sessionVariables = env;

    # home.sessionVariables alone doesn't reach shells in a running session:
    # hm-session-vars.sh is sourced once per login (guarded by an exported
    # __HM_SESS_VARS_SOURCED), so a changed or newly added option only shows
    # up after logging out and in. Exporting from .zshrc applies it to every
    # new zsh.
    programs.zsh.initContent = lib.mkMerge [
      (lib.mkIf (env != { }) (
        lib.concatStringsSep "\n" (lib.mapAttrsToList (k: v: "export ${k}=${lib.escapeShellArg v}") env)
      ))
      (lib.mkIf cfg.enableZshIntegration ''
        source ${cfg.package}/share/hey/hey.zsh
      '')
    ];

    programs.kitty.keybindings = lib.mkIf cfg.kitty.enable {
      ${cfg.kitty.key} = launch;
    };
  };
}
