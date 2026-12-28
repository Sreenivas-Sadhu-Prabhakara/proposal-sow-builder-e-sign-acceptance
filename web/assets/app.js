/* Proposal & SOW Builder workspace. Every number is worked out by the server
   in paise or centavos; this script only shows what it is sent, and builds
   every element with textContent so typed text never runs as code. */
(function () {
  "use strict";
  var $ = function (id) { return document.getElementById(id); };
  var S = null;          // /api/state
  var P = null;          // /api/proposal for the current one
  var current = "";
  var draftSections = [], draftLines = [];
  var dirty = "";        // id of the proposal whose on-screen draft has edits not yet saved

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }
  function opt(value, label) { var o = el("option", null, label); o.value = value; return o; }
  function btn(label, cls, fn) { var b = el("button", cls || "mini", label); b.type = "button"; b.addEventListener("click", fn); return b; }
  function flash(msg, level) {
    var f = $("flash"); f.textContent = msg; f.hidden = !msg; f.setAttribute("data-level", level || "");
    if (msg) f.scrollIntoView({ block: "nearest" });
  }
  function api(method, path, body) {
    var o = { method: method, headers: {} };
    if (method !== "GET") { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(body || {}); }
    return fetch(path, o).then(function (r) {
      return r.json().then(function (j) { if (!r.ok) throw new Error(j.error || r.statusText); return j; });
    });
  }
  function fail(e) { flash(e.message, "bad"); }
  function fill(sel, items, keep) {
    var first = sel.options[0]; sel.textContent = ""; if (keep && first) sel.appendChild(first);
    items.forEach(function (i) { sel.appendChild(opt(i[0], i[1])); });
  }
  function short(h) { return h ? h.slice(0, 16) + "…" : ""; }

  // ---------- tabs ----------
  var tabs = document.querySelectorAll("[data-tab]");
  function show(name) {
    tabs.forEach(function (t) { var on = t.getAttribute("data-tab") === name; t.setAttribute("aria-pressed", on ? "true" : "false"); $("panel-" + t.getAttribute("data-tab")).hidden = !on; });
  }
  tabs.forEach(function (t) { t.addEventListener("click", function () { show(t.getAttribute("data-tab")); }); });

  // ---------- load ----------
  function load() {
    return api("GET", "/api/state").then(function (s) {
      S = s; renderState();
      if (current && !s.proposals.some(function (p) { return p.id === current; })) current = "";
      return current ? loadProposal() : renderProposal();
    }).catch(fail);
  }
  function loadProposal() {
    return api("GET", "/api/proposal?id=" + encodeURIComponent(current)).then(function (p) { P = p; renderProposal(); }).catch(fail);
  }

  function renderState() {
    fill($("current"), S.proposals.map(function (p) { return [p.id, p.id + " · " + (p.title || "untitled") + " · " + p.state]; }), true);
    $("current").value = current;
    fill($("pick-block"), S.blocks.map(function (b) { return [b.id, b.kind + ": " + b.title]; }), true);
    fill($("pick-rate"), S.rates.map(function (r) { return [r.id, (r.code ? r.code + " · " : "") + r.description + " · " + r.rateText + " per " + r.unit]; }), true);
    if (!$("b-kind").options.length) fill($("b-kind"), S.blockKinds.map(function (k) { return [k, k]; }));
    if ($("d-tax").options.length < 2) Object.keys(S.taxNotes).forEach(function (k) { $("d-tax").appendChild(opt(k, k + ": " + S.taxNotes[k])); });

    var alerts = $("alerts"); alerts.textContent = "";
    if (!S.chain.ok) alerts.appendChild(el("p", "alert bad", "The record is broken at " + S.chain.problem + " See Record and settings."));
    if (!S.shareAddr) alerts.appendChild(el("p", "alert warn", "The client-link server is off, so no link you send will open for anyone. Start the tool with -share-addr (see the README)."));
    else if (S.linkWarning) alerts.appendChild(el("p", "alert warn", S.linkWarning));

    renderList(); renderBlocks(); renderRates(); renderRecord();
  }

  function chip(state) { return el("span", "chip " + ({ accepted: "green", issued: "amber", draft: "grey" }[state] || "red"), state); }

  function renderList() {
    var box = $("list"); box.textContent = "";
    $("list-empty").hidden = S.proposals.length > 0;
    S.proposals.forEach(function (p) {
      var c = el("div", "item");
      var h = el("div", "head"); h.appendChild(chip(p.state)); h.appendChild(el("span", "name", p.id + " · " + (p.title || "untitled")));
      c.appendChild(h);
      c.appendChild(el("p", "meta", (p.client || "no client yet") + (p.draftTotal ? " · draft total " + p.draftTotal : "")));
      c.appendChild(el("p", "meta", p.stateText));
      var row = el("div", "acts");
      row.appendChild(btn("Open draft", null, function () { choose(p.id, "edit"); }));
      row.appendChild(btn("Send and track", null, function () { choose(p.id, "send"); }));
      row.appendChild(btn("Duplicate", null, function () {
        api("POST", "/api/duplicate?id=" + encodeURIComponent(p.id)).then(function (q) { flash(q.id + " started as a copy of " + p.id + ". Set its valid-until date.", "ok"); choose(q.id, "edit"); }).catch(fail);
      }));
      if (p.state === "draft") row.appendChild(btn("Delete", "mini danger", function () {
        if (!confirm("Delete " + p.id + "? It has never been issued.")) return;
        api("DELETE", "/api/proposal?id=" + encodeURIComponent(p.id)).then(function () { flash(p.id + " deleted.", "ok"); load(); }).catch(fail);
      }));
      c.appendChild(row); box.appendChild(c);
    });
  }

  function choose(id, tab) { current = id; $("current").value = id; loadProposal().then(function () { show(tab); }); }
  $("current").addEventListener("change", function () { current = this.value; P = null; current ? loadProposal() : renderProposal(); });
  $("new-proposal").addEventListener("click", function () {
    api("POST", "/api/proposal", {}).then(function (p) { flash(p.id + " started.", "ok"); current = p.id; return load(); }).then(function () { show("edit"); }).catch(fail);
  });

  // ---------- draft ----------
  function renderProposal() {
    var has = !!(current && P);
    $("draft").hidden = !has; $("edit-none").hidden = has;
    $("send-body").hidden = !has; $("send-none").hidden = has;
    $("edit-id").textContent = has ? P.id : ""; $("send-id").textContent = has ? P.id : "";
    if (!has) return;
    // A reload must not wipe edits that are not saved yet, and Issue must not freeze an older draft than the one on screen.
    var keep = dirty === P.id;
    if (!keep) dirty = "";
    var d = P.draft;
    if (!keep) {
      $("d-title").value = d.title; $("d-client").value = d.clientName; $("d-org").value = d.clientOrg;
      $("d-email").value = d.clientEmail; $("d-phone").value = d.clientPhone; $("d-market").value = d.market;
      $("d-currency").value = d.currency; $("d-valid").value = d.validUntil; $("d-tax").value = d.taxNote;
      draftSections = d.sections.map(function (s) { return { kind: s.kind, title: s.title, body: s.body, fromBlock: s.fromBlock || "" }; });
      draftLines = P.lines.map(function (l) { return { fromRate: l.fromRate || "", description: l.description, unit: l.unit, qty: l.qtyPlain, rate: l.ratePlain, amount: l.amountText }; });
      renderSections(); renderLines();
    }
    var v = P.view;
    $("draft-total").textContent = (v.draftTotal ? "Draft total, as saved: " + v.draftTotal + "." : "") + (keep ? " You have changes that are not saved yet." : "");
    var miss = $("missing"); miss.textContent = "";
    if (v.missing.length) miss.appendChild(el("p", "note", "Before it can be issued it still needs: " + v.missing.join("; ") + "."));
    var iss = $("edit-issued");
    iss.hidden = !v.versions.length;
    iss.textContent = v.versions.length ? "Version " + v.versions.length + " has been issued. Saving here changes only the draft; the client still sees version " + v.versions.length + " until you issue a new one." + (v.draftChanged ? " The saved draft now differs from it." : "") : "";
    renderSend();
  }

  function renderSections() {
    var box = $("sections"); box.textContent = "";
    if (!draftSections.length) box.appendChild(el("p", "empty", "No sections yet. Insert a block or add a blank section."));
    draftSections.forEach(function (s, i) {
      var c = el("div", "editrow"), n = i + 1;
      var top = el("div", "row2");
      var f1 = el("div", "field"), l1 = el("label", null, "Section " + n + " kind"), k = el("select");
      l1.htmlFor = k.id = "s-kind-" + i; S.blockKinds.forEach(function (x) { k.appendChild(opt(x, x)); }); k.value = s.kind;
      k.addEventListener("change", function () { s.kind = k.value; });
      f1.appendChild(l1); f1.appendChild(k);
      var f2 = el("div", "field"), l2 = el("label", null, "Section " + n + " heading"), t = el("input");
      t.type = "text"; t.maxLength = 200; l2.htmlFor = t.id = "s-title-" + i; t.value = s.title;
      t.addEventListener("input", function () { s.title = t.value; });
      f2.appendChild(l2); f2.appendChild(t);
      top.appendChild(f1); top.appendChild(f2); c.appendChild(top);
      var f3 = el("div", "field"), l3 = el("label", null, "Section " + n + " text"), b = el("textarea");
      b.rows = 4; l3.htmlFor = b.id = "s-body-" + i; b.value = s.body;
      if (s.fromBlock) l3.appendChild(el("span", "hint", " copied from block " + s.fromBlock));
      b.addEventListener("input", function () { s.body = b.value; });
      f3.appendChild(l3); f3.appendChild(b); c.appendChild(f3);
      var acts = el("div", "acts");
      if (i > 0) acts.appendChild(btn("Move up", null, function () { draftSections.splice(i - 1, 0, draftSections.splice(i, 1)[0]); renderSections(); }));
      acts.appendChild(btn("Remove", "mini danger", function () { draftSections.splice(i, 1); renderSections(); }));
      c.appendChild(acts); box.appendChild(c);
    });
  }

  function renderLines() {
    var box = $("lines"); box.textContent = "";
    if (!draftLines.length) box.appendChild(el("p", "empty", "No priced lines. A proposal can be issued without any, and then says so."));
    draftLines.forEach(function (l, i) {
      var c = el("div", "editrow line"), n = i + 1;
      var g = el("div", "linegrid");
      [["description", "Line " + n + " item", 300, "text"], ["unit", "Unit", 40, "text"], ["qty", "Quantity", 16, "decimal"], ["rate", "Rate", 24, "decimal"]].forEach(function (f) {
        var w = el("div", "field"), lab = el("label", null, f[1]), inp = el("input");
        inp.type = "text"; inp.maxLength = f[2]; if (f[3] === "decimal") inp.inputMode = "decimal";
        lab.htmlFor = inp.id = "l-" + f[0] + "-" + i; inp.value = l[f[0]];
        inp.addEventListener("input", function () { l[f[0]] = inp.value; l.amount = ""; amt.textContent = "save to work out"; });
        w.appendChild(lab); w.appendChild(inp); g.appendChild(w);
      });
      c.appendChild(g);
      var foot = el("div", "acts"), amt = el("span", "amount", l.amount || "save to work out");
      foot.appendChild(el("span", "meta", (l.fromRate ? "from rate " + l.fromRate + " · " : "") + "amount: "));
      foot.appendChild(amt);
      foot.appendChild(btn("Remove", "mini danger", function () { draftLines.splice(i, 1); renderLines(); }));
      c.appendChild(foot); box.appendChild(c);
    });
  }

  function edited(ev) { if (current && ev.target.id !== "pick-block" && ev.target.id !== "pick-rate") dirty = current; }
  $("draft").addEventListener("input", edited);
  $("draft").addEventListener("change", edited);
  $("draft").addEventListener("click", function (ev) { var b = ev.target.closest("button"); if (b && b.type === "button") edited(ev); });
  $("add-section").addEventListener("click", function () { draftSections.push({ kind: "scope", title: "", body: "", fromBlock: "" }); renderSections(); });
  $("add-block").addEventListener("click", function () {
    var id = $("pick-block").value, b = S.blocks.filter(function (x) { return x.id === id; })[0];
    if (!b) { flash("Choose a block to insert.", "bad"); return; }
    draftSections.push({ kind: b.kind, title: b.title, body: b.body, fromBlock: b.id }); renderSections();
  });
  $("add-line").addEventListener("click", function () { draftLines.push({ fromRate: "", description: "", unit: "", qty: "1", rate: "", amount: "" }); renderLines(); });
  $("add-rate").addEventListener("click", function () {
    var id = $("pick-rate").value, r = S.rates.filter(function (x) { return x.id === id; })[0];
    if (!r) { flash("Choose a rate to add.", "bad"); return; }
    var cur = $("d-currency").value;
    if (cur && cur !== r.currency) { flash("That rate is in " + r.currency + " and this proposal is in " + cur + ". This tool does no currency conversion.", "bad"); return; }
    if (!cur) $("d-currency").value = r.currency;
    draftLines.push({ fromRate: r.id, description: r.description, unit: r.unit, qty: "1", rate: r.ratePlain, amount: "" }); renderLines();
  });

  $("draft").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var body = { title: $("d-title").value, clientName: $("d-client").value, clientOrg: $("d-org").value, clientEmail: $("d-email").value,
      clientPhone: $("d-phone").value, market: $("d-market").value, currency: $("d-currency").value, taxNote: $("d-tax").value,
      validUntil: $("d-valid").value, sections: draftSections,
      lines: draftLines.map(function (l) { return { fromRate: l.fromRate, description: l.description, unit: l.unit, qty: l.qty, rate: l.rate }; }) };
    api("PUT", "/api/proposal?id=" + encodeURIComponent(current), body).then(function () { dirty = ""; flash("Draft saved.", "ok"); return load(); }).catch(fail);
  });

  // ---------- send ----------
  function renderSend() {
    var v = P.view, st = $("send-state"); st.textContent = "";
    var box = el("div", "verdict " + (v.state === "accepted" ? "yes" : v.state === "issued" || v.state === "draft" ? "unknown" : "no"));
    box.appendChild(el("div", "k", "Status"));
    box.appendChild(el("div", "v", v.state === "issued" ? "Issued, not accepted" : v.state.charAt(0).toUpperCase() + v.state.slice(1)));
    box.appendChild(el("div", "sub", v.stateText));
    st.appendChild(box);
    if (v.draftChanged) st.appendChild(el("p", "alert warn", "The saved draft (or your business details) differs from version " + v.versions.length + ". The client sees version " + v.versions.length + " until you issue a new one."));
    if (v.opensCapped) st.appendChild(el("p", "alert warn", "More than " + v.opensLatest + " opens: further opens are not being recorded."));
    $("issue").disabled = v.state === "accepted";
    $("issue").textContent = "Issue version " + (v.versions.length + 1);

    var vb = $("versions"); vb.textContent = "";
    if (!v.versions.length) vb.appendChild(el("p", "empty", "Nothing issued yet. Nothing has gone to the client."));
    v.versions.slice().reverse().forEach(function (x) {
      var c = el("div", "item");
      var h = el("div", "head"); h.appendChild(chip(x.state === "live" ? "issued" : x.state)); h.appendChild(el("span", "name", "Version " + x.version + " · " + x.total));
      c.appendChild(h);
      c.appendChild(el("p", "meta", "Issued " + x.issuedAt + " UTC · opened in a browser " + x.opens + " time" + (x.opens === 1 ? "" : "s")));
      if (x.why) c.appendChild(el("p", "meta", x.why));
      var fp = el("p", "meta"); fp.appendChild(el("span", null, "Fingerprint ")); fp.appendChild(el("code", "wrapcode", x.contentHash)); c.appendChild(fp);
      var lk = el("p", "meta");
      lk.appendChild(el("span", null, "Client link: "));
      lk.appendChild(x.link ? el("code", "wrapcode", x.link) : el("span", null, "set the client link address first"));
      c.appendChild(lk);
      var acts = el("div", "acts"), a = el("a", "mini", "Preview as the client sees it");
      a.href = "/p/" + x.token; a.target = "_blank"; a.rel = "noopener"; acts.appendChild(a);
      c.appendChild(acts); vb.appendChild(c);
    });

    var ab = $("acceptance"); ab.textContent = "";
    var a = v.acceptance;
    if (!a) ab.appendChild(el("p", "empty", "Not accepted." + (v.versions.length ? " Nothing here means no acceptance has been recorded, not that the client has refused." : "")));
    else {
      if (a.emailMismatch) ab.appendChild(el("p", "alert warn", "Accepted with the email " + a.signer.email + ", not " + a.intendedEmail + " that version " + a.version + " was addressed to. Whoever holds the link can accept; confirm with your client that this was them."));
      var dl = el("dl", "parties");
      [["Accepted at", a.at + " UTC (this computer's clock)"], ["Version", a.version], ["Name typed", a.signer.name], ["Email typed", a.signer.email],
       ["For", a.signer.org || "not given"], ["Connection", a.remote + " (a tunnel or proxy shows its own address)"], ["Browser", a.agent], ["Receipt code", a.receipt]]
        .forEach(function (p) { var d = el("div"); d.appendChild(el("dt", null, p[0])); d.appendChild(el("dd", p[0] === "Receipt code" ? "wrapcode" : null, String(p[1]))); dl.appendChild(d); });
      ab.appendChild(dl);
      ab.appendChild(el("p", "statement", a.signer.statement));
    }

    var tl = $("activity"); tl.textContent = "";
    if (!v.activity.length) tl.appendChild(el("li", "empty", "No events yet."));
    v.activity.forEach(function (x) { var li = el("li"); li.appendChild(el("span", "when", "#" + x.seq + " · " + x.at)); li.appendChild(el("span", null, x.text)); tl.appendChild(li); });
    $("evidence").href = "/api/evidence?id=" + encodeURIComponent(P.id);
    $("prepared").hidden = true;
  }

  $("issue").addEventListener("click", function () {
    if (dirty === current) { flash("The draft has changes that are not saved. Save the draft first: issuing freezes the saved draft, not what is on screen.", "bad"); return; }
    api("POST", "/api/issue?id=" + encodeURIComponent(current)).then(function (x) { flash("Version " + x.version + " issued. Prepare the message and send it yourself.", "ok"); return load(); }).catch(fail);
  });
  document.querySelectorAll("[data-prepare]").forEach(function (b) {
    b.addEventListener("click", function () {
      var ch = b.getAttribute("data-prepare");
      api("POST", "/api/prepare", { id: current, channel: ch }).then(function (m) {
        return load().then(function () {
          $("prepared").hidden = false; $("msg").value = m.text;
          var o = $("msg-open"); o.hidden = !m.href; if (m.href) { o.href = m.href; o.textContent = ch === "email" ? "Open in your mail app" : "Open WhatsApp"; }
          $("sent-channel").value = ch === "copy" ? "other" : ch;
          flash("Message prepared. It has not been sent: send it yourself, then mark it sent.", "ok");
        });
      }).catch(fail);
    });
  });
  $("msg-copy").addEventListener("click", function () {
    var t = $("msg"); t.select();
    (navigator.clipboard ? navigator.clipboard.writeText(t.value) : Promise.reject(new Error("copy it by hand")))
      .then(function () { flash("Copied.", "ok"); }).catch(function () { flash("Could not copy automatically; the text is selected, copy it by hand.", "bad"); });
  });
  $("mark-sent").addEventListener("click", function () {
    api("POST", "/api/sent", { id: current, channel: $("sent-channel").value, note: $("sent-note").value }).then(function () { $("sent-note").value = ""; flash("Recorded as sent by you.", "ok"); return load(); }).catch(fail);
  });
  $("withdraw").addEventListener("click", function () {
    if (!confirm("Withdraw the live version? Its link will stop accepting.")) return;
    api("POST", "/api/withdraw", { id: current, note: $("withdraw-note").value }).then(function () { $("withdraw-note").value = ""; flash("Withdrawn.", "ok"); return load(); }).catch(fail);
  });

  // ---------- blocks ----------
  function renderBlocks() {
    var box = $("blocks"); box.textContent = ""; $("blocks-empty").hidden = S.blocks.length > 0;
    S.blocks.forEach(function (b) {
      var c = el("div", "item");
      var h = el("div", "head"); h.appendChild(el("span", "chip grey", b.kind)); h.appendChild(el("span", "name", b.title)); c.appendChild(h);
      c.appendChild(el("p", "meta prewrap", b.body.length > 240 ? b.body.slice(0, 240) + "…" : b.body));
      var acts = el("div", "acts");
      acts.appendChild(btn("Edit", null, function () { $("b-id").value = b.id; $("b-kind").value = b.kind; $("b-title").value = b.title; $("b-body").value = b.body; $("b-title").focus(); }));
      acts.appendChild(btn("Delete", "mini danger", function () {
        if (!confirm("Delete block " + b.title + "? Proposals that copied it keep their copy.")) return;
        api("DELETE", "/api/block?id=" + encodeURIComponent(b.id)).then(load).catch(fail);
      }));
      c.appendChild(acts); box.appendChild(c);
    });
  }
  function clearBlock() { $("b-id").value = ""; $("b-title").value = ""; $("b-body").value = ""; }
  $("b-clear").addEventListener("click", clearBlock);
  $("block-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "/api/block", { id: $("b-id").value, kind: $("b-kind").value, title: $("b-title").value, body: $("b-body").value })
      .then(function () { clearBlock(); flash("Block saved.", "ok"); return load(); }).catch(fail);
  });

  // ---------- rates ----------
  function renderRates() {
    var box = $("rates"); box.textContent = ""; $("rates-empty").hidden = S.rates.length > 0;
    S.rates.forEach(function (r) {
      var c = el("div", "item");
      var h = el("div", "head"); h.appendChild(el("span", "chip grey", r.currency)); h.appendChild(el("span", "name", (r.code ? r.code + " · " : "") + r.description)); c.appendChild(h);
      c.appendChild(el("p", "meta", r.rateText + " per " + r.unit));
      var acts = el("div", "acts");
      acts.appendChild(btn("Edit", null, function () { $("r-id").value = r.id; $("r-code").value = r.code; $("r-desc").value = r.description; $("r-unit").value = r.unit; $("r-currency").value = r.currency; $("r-rate").value = r.ratePlain; $("r-desc").focus(); }));
      acts.appendChild(btn("Delete", "mini danger", function () {
        if (!confirm("Delete the rate " + r.description + "? Proposals keep the rate they copied.")) return;
        api("DELETE", "/api/rate?id=" + encodeURIComponent(r.id)).then(load).catch(fail);
      }));
      c.appendChild(acts); box.appendChild(c);
    });
  }
  function clearRate() { ["r-id", "r-code", "r-desc", "r-unit", "r-rate"].forEach(function (i) { $(i).value = ""; }); }
  $("r-clear").addEventListener("click", clearRate);
  $("rate-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "/api/rate", { id: $("r-id").value, code: $("r-code").value, description: $("r-desc").value, unit: $("r-unit").value, currency: $("r-currency").value, rate: $("r-rate").value })
      .then(function () { clearRate(); flash("Rate saved.", "ok"); return load(); }).catch(fail);
  });

  // ---------- record and settings ----------
  function renderRecord() {
    var c = S.chain, box = $("chain"); box.textContent = "";
    var v = el("div", "verdict " + (c.ok ? "yes" : "no"));
    v.appendChild(el("div", "k", "Record check, " + c.entries + " entries"));
    v.appendChild(el("div", "v", c.ok ? "Every entry is intact" : "Broken at entry " + c.broken));
    v.appendChild(el("div", "sub", c.ok ? (c.entries ? "Last entry hash " + short(c.head) : "The record is empty: nothing has been issued yet.") : c.problem));
    box.appendChild(v);
    $("s-name").value = S.settings.providerName; $("s-email").value = S.settings.providerEmail; $("s-base").value = S.settings.baseUrl;
    var sh = $("share-status"); sh.textContent = "";
    sh.appendChild(el("p", "note", S.shareAddr ? "Client-link server: listening on " + S.shareAddr + ". It serves client pages only, never this workspace." : "Client-link server: off. Start the tool with -share-addr 127.0.0.1:PORT and point your tunnel or reverse proxy at that port; set the address your client will type above."));
    if (S.linkWarning) sh.appendChild(el("p", "alert warn", S.linkWarning));
    $("data-file-full").textContent = S.dataFile;
  }
  $("settings").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "/api/settings", { providerName: $("s-name").value, providerEmail: $("s-email").value, baseUrl: $("s-base").value })
      .then(function () { flash("Saved.", "ok"); return load(); }).catch(fail);
  });

  load();
})();
