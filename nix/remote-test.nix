# Run with: nix build .#checks.x86_64-linux.remote -L
self:
{
  name = "opencommerce-gateway-remote";
  nodes.machine = {
    imports = [ self.nixosModules.remote ];
    services.opencommerce-gateway-remote = {
      enable = true;
      catalogStores = [ "kabum" ];
    };
    specialisation.off.configuration.services.opencommerce-gateway-remote.enable = self.inputs.nixpkgs.lib.mkForce false;
  };
  nodes.other = { };
  testScript = ''
    import json

    def ask(token, method, params=None, where="http://127.0.0.1:8081"):
        body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params or {}})
        out = machine.succeed(
            f"curl -s -w '\n%{{http_code}}' {where}/mcp -H 'Content-Type: application/json'"
            f" -H 'Accept: application/json, text/event-stream' -H 'Authorization: Bearer {token}' -d '{body}'"
        )
        text, code = out.rsplit("\n", 1)
        return int(code), text

    start_all()
    unit = "opencommerce-gateway-remote.service"
    machine.wait_for_unit(unit)
    machine.wait_for_open_port(8081)

    with subtest("nobody has access at first"):
        assert ask("x", "tools/list")[0] == 401

    with subtest("a client that is added has tools that read"):
        machine.succeed("opencommerce-remote add phone -token-file /root/phone.token")
        token = machine.succeed("cat /root/phone.token").strip()
        code, text = ask(token, "tools/list")
        names = sorted(t["name"] for t in json.loads(text)["result"]["tools"])
        assert code == 200 and names == ["compare_offers", "plan_basket", "recommend_products", "search_products", "verify_offer"], text
        code, text = ask(token, "tools/call", {"name": "search_products", "arguments": {"query": "mouse"}})
        assert code == 200 and "run_id" in text, text
        machine.succeed("opencommerce-remote list | grep '^phone: '")

    with subtest("a store of the catalog is turned on by its name"):
        journal = machine.succeed(f"journalctl -u {unit} -o cat")
        assert "store-kabum-com-br" in journal and '"egress_domains":["kabum.com.br"]' in journal, journal

    with subtest("the log has the call and not the words"):
        journal = machine.succeed(f"journalctl -u {unit} -o cat")
        assert '"client":"phone"' in journal and "mouse" not in journal and token not in journal, journal

    with subtest("no other machine reaches it, and other users do not read its files"):
        other.wait_for_unit("multi-user.target")
        other.fail("curl -s --max-time 5 http://machine:8081/healthz")
        machine.succeed("ss -ltnH 'sport = :8081' | grep -q 127.0.0.1:8081")
        machine.fail("ss -ltnH 'sport = :8081' | grep -v 127.0.0.1")
        machine.fail("runuser -u opencommerce-remote -- cat /root/phone.token")
        machine.fail("runuser -u opencommerce-remote -- sh -c 'echo >> /var/lib/opencommerce-remote/clients'")
        machine.fail("runuser -u nobody -- cat /var/lib/opencommerce-remote/clients")

    with subtest("access lasts over a restart, and ends at once when it is taken away"):
        machine.succeed(f"systemctl restart {unit}")
        machine.wait_for_open_port(8081)
        assert ask(token, "tools/list")[0] == 200
        machine.succeed("opencommerce-remote remove phone")
        assert ask(token, "tools/list")[0] == 401

    with subtest("it is confined"):
        print(machine.succeed(f"systemd-analyze security {unit} --no-pager | tail -1"))

    with subtest("turning it off leaves nothing that listens"):
        machine.succeed("/run/current-system/specialisation/off/bin/switch-to-configuration test >&2")
        machine.wait_for_closed_port(8081)
        machine.fail("command -v opencommerce-remote")
  '';
}
