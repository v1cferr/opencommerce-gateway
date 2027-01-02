# `gateway remote` as a service of its own user. It listens on this machine
# only and opens no port of the firewall: what brings requests from outside,
# such as a tunnel, is not part of this. See docs/REMOTE-MCP.md.
{ config, lib, pkgs, ... }:

let
  cfg = config.services.opencommerce-gateway-remote;
  name = "opencommerce-remote";
  state = "/var/lib/${name}";
  clients = "${state}/clients";
  # Changes who has access, as root: opencommerce-remote add|remove|list. The
  # service can read that file, and not change it.
  admin = pkgs.writeShellScriptBin name ''
    OCG_REMOTE_CLIENTS_FILE=${clients} exec ${lib.getExe cfg.package} remote "$@"
  '';
  # The same file that the gateway has inside, so a name that it does not know,
  # or a store that cannot be read, is an error when the system is built.
  catalog = lib.filter (s: s.status == "live" && lib.elem (s.advice or "") [ "activate" "limits" ]) (lib.importJSON ../internal/stores/catalog.json);
  # systemd reads % in a unit as the start of a name.
  escape = lib.replaceStrings [ "%" ] [ "%%" ];
in
{
  options.services.opencommerce-gateway-remote = {
    enable = lib.mkEnableOption "the read-only profile of OpenCommerce Gateway for agents on other machines";
    package = lib.mkOption {
      type = lib.types.package;
      description = "The gateway.";
    };
    port = lib.mkOption {
      type = lib.types.port;
      default = 8081;
      description = "Port on 127.0.0.1.";
    };
    allowedDomains = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "www.store.example" ];
      description = "Domains that pages may be read from, besides those of catalogStores.";
    };
    catalogStores = lib.mkOption {
      type = lib.types.listOf (lib.types.enum (map (s: s.id) catalog));
      default = [ ];
      example = [ "kabum" "patoloco" ];
      description = ''
        Stores of the gateway's catalog to search, by name. Each adds its domain
        to those that may be read. `gateway stores` lists them, with what their
        terms of use say.
      '';
    };
    stores = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      example = [ "www.store.example" ];
      description = "Hosts that are not in the catalog, whose sitemap is searched. They have to be in allowedDomains too.";
    };
    databaseUrl = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "postgres://ocg_remote@127.0.0.1:5432/opencommerce?sslmode=disable";
      description = ''
        For get_offer and price_history, with the role of
        deploy/postgres/remote-reader.sql. Without a password: everyone on this
        machine can read it here.
      '';
    };
    databasePasswordFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      description = "File with the password of that role, which only root has to be able to read.";
    };
    environment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      example = { OCG_LOG_LEVEL = "warn"; };
      description = "Other settings of the gateway. No secrets: use files.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [{
      assertion = cfg.databaseUrl == null || (builtins.match "[a-z]+://[^@]*:[^@]*@.*" cfg.databaseUrl == null && !lib.hasInfix "password" cfg.databaseUrl);
      message = "services.opencommerce-gateway-remote.databaseUrl has a password, which would be in the Nix store: use databasePasswordFile.";
    }];

    users.users.${name} = { isSystemUser = true; group = name; };
    users.groups.${name} = { };
    environment.systemPackages = [ admin ];

    # Nobody has access until someone is added.
    systemd.tmpfiles.rules = [
      "d ${state} 0750 root ${name} -"
      "d ${state}/discovery 0700 ${name} ${name} -"
      "f ${clients} 0640 root ${name} -"
    ];

    systemd.services.opencommerce-gateway-remote = {
      description = "OpenCommerce Gateway, read-only profile for remote agents";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" "systemd-tmpfiles-setup.service" ];
      environment = cfg.environment // {
        OCG_REMOTE_ADDR = "127.0.0.1:${toString cfg.port}";
        OCG_REMOTE_CLIENTS_FILE = clients;
        OCG_EGRESS_ALLOWED_DOMAINS = lib.concatStringsSep "," cfg.allowedDomains;
        OCG_DISCOVERY_STORES = lib.concatStringsSep "," cfg.stores;
        OCG_STORES = lib.concatStringsSep "," cfg.catalogStores;
        OCG_DISCOVERY_DIR = "${state}/discovery";
      } // lib.optionalAttrs (cfg.databaseUrl != null) {
        OCG_DATABASE_URL = escape cfg.databaseUrl;
      } // lib.optionalAttrs (cfg.databasePasswordFile != null) {
        OCG_DATABASE_PASSWORD_FILE = "%d/database-password";
      };
      serviceConfig = {
        ExecStart = "${lib.getExe cfg.package} remote";
        User = name;
        Group = name;
        Restart = "on-failure";
        RestartSec = 5;
        LoadCredential = lib.optional (cfg.databasePasswordFile != null) "database-password:${cfg.databasePasswordFile}";
        ReadWritePaths = [ "${state}/discovery" ];
        MemoryMax = "1G";
        TasksMax = 256;
        UMask = "0077";
        CapabilityBoundingSet = "";
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        NoNewPrivileges = true;
        PrivateDevices = true;
        PrivateTmp = true;
        ProcSubset = "pid";
        ProtectClock = true;
        ProtectControlGroups = true;
        ProtectHome = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        ProtectProc = "invisible";
        ProtectSystem = "strict";
        RestrictAddressFamilies = [ "AF_INET" "AF_INET6" "AF_UNIX" ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        SystemCallArchitectures = "native";
        SystemCallFilter = [ "@system-service" "~@privileged" ];
      };
    };
  };
}
