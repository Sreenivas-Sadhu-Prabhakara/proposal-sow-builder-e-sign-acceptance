/* The client's page for one proposal link. Builds every element with
   textContent, so nothing typed into a proposal can run as code here. */
(function () {
  "use strict";
  var token = location.pathname.split("/")[2] || "";
  var base = "/p/" + encodeURIComponent(token);
  var data = null;
  var $ = function (id) { return document.getElementById(id); };

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }
  function flash(msg, level) {
    var f = $("flash");
    f.textContent = msg; f.hidden = !msg; f.setAttribute("data-level", level || "");
  }
  function post(path, body) {
    return fetch(base + path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })
      .then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error || r.statusText); return j; }); });
  }
  function local(utc, zone) {
    var d = new Date(utc);
    if (isNaN(d)) return utc;
    var off = zone === "PHT" ? 480 : 330;
    var t = new Date(d.getTime() + off * 60000).toISOString().replace("T", " ").slice(0, 16);
    return t + " " + zone + " (" + utc + ")";
  }

  function render() {
    var v = data.version, doc = $("doc");
    document.title = v.proposal + " v" + v.version + " · " + v.title;
    $("brand-name").textContent = v.provider.name || "Proposal";
    doc.textContent = "";
    var head = el("header", "dochead");
    head.appendChild(el("p", "eyebrow", "Proposal " + v.proposal + " · version " + v.version));
    head.appendChild(el("h1", null, v.title));
    var parties = el("dl", "parties");
    [["From", [v.provider.name, v.provider.email]], ["For", [v.client.name, v.client.org, v.client.email]],
     ["Issued", [local(data.issuedAt, v.marketZone)]], ["Valid until", [v.validUntil + ", end of day " + v.marketZone]]]
      .forEach(function (p) {
        var d = el("div"); d.appendChild(el("dt", null, p[0]));
        d.appendChild(el("dd", null, p[1].filter(Boolean).join(" · ")));
        parties.appendChild(d);
      });
    head.appendChild(parties);
    doc.appendChild(head);

    v.sections.forEach(function (s) {
      var sec = el("section", "docsec");
      sec.appendChild(el("h2", null, s.title || s.kind));
      sec.appendChild(el("div", "body", s.body));
      doc.appendChild(sec);
    });

    var price = el("section", "docsec");
    price.appendChild(el("h2", null, "Price (" + v.currency + ")"));
    if (!v.lineViews.length) {
      price.appendChild(el("p", "empty", "This version has no priced lines."));
    } else {
      var wrap = el("div", "tablewrap"); wrap.tabIndex = 0;
      var t = el("table", "breakdown lines"), hr = el("tr");
      ["Item", "Qty", "Unit", "Rate", "Amount"].forEach(function (h, i) { var th = el("th", i ? "num" : null, h); th.scope = "col"; hr.appendChild(th); });
      var th = el("thead"); th.appendChild(hr); t.appendChild(th);
      var tb = el("tbody");
      v.lineViews.forEach(function (l) {
        var tr = el("tr");
        [["Item", l.description, null], ["Qty", l.qty, "num"], ["Unit", l.unit, "num"], ["Rate", l.rate, "num"], ["Amount", l.amount, "num"]]
          .forEach(function (c) { var td = el("td", c[2], c[1]); td.setAttribute("data-label", c[0]); tr.appendChild(td); });
        tb.appendChild(tr);
      });
      var tot = el("tr", "total"), a = el("td", null, "Total"), b = el("td", "num", v.totalText);
      a.colSpan = 4; a.setAttribute("data-label", ""); b.setAttribute("data-label", "Total");
      tot.appendChild(a); tot.appendChild(b); tb.appendChild(tot);
      t.appendChild(tb); wrap.appendChild(t); price.appendChild(wrap);
      price.appendChild(el("p", "hint", "Each line is quantity × rate rounded half up to the nearest " + (v.currency === "PHP" ? "centavo" : "paisa") + "; the total is the sum of the rounded lines."));
    }
    price.appendChild(el("p", "taxline", v.taxText));
    doc.appendChild(price);
    var fp = el("p", "fingerprint");
    fp.appendChild(el("span", null, "Content fingerprint (SHA-256) of this version: "));
    fp.appendChild(el("code", null, data.contentHash));
    doc.appendChild(fp);
    doc.hidden = false;

    var banner = $("banner"); banner.textContent = "";
    if (data.why) banner.appendChild(el("p", "verdict-line " + (data.preview ? "warn" : "bad"), data.why));
    $("accept").hidden = !data.canAccept;
    if (data.accepted) showReceipt(data.accepted);
    statement();
  }

  function statement() {
    if (!data) return;
    var name = $("a-name").value.trim() || "[your name]", org = $("a-org").value.trim();
    $("a-statement").textContent = data.statementTemplate.replace("{name}", name).replace("{org}", org ? ", for " + org : "");
  }

  function showReceipt(r) {
    var b = $("receipt-body"); b.textContent = "";
    var dl = el("dl", "parties");
    [["Accepted", local(r.at, data.version.marketZone)], ["By", r.name + (r.org ? ", for " + r.org : "")], ["Email", r.email],
     ["Version", data.version.proposal + " version " + r.version], ["Receipt code", r.receipt]].forEach(function (p) {
      var d = el("div"); d.appendChild(el("dt", null, p[0]));
      d.appendChild(el("dd", p[0] === "Receipt code" ? "mono" : null, p[1])); dl.appendChild(d);
    });
    b.appendChild(dl);
    b.appendChild(el("p", "statement", r.statement));
    $("receipt").hidden = false;
    $("accept").hidden = true;
  }

  ["a-name", "a-org"].forEach(function (id) { $(id).addEventListener("input", statement); });
  $("print").addEventListener("click", function () { window.print(); });
  $("accept-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var btn = $("a-submit"); btn.disabled = true;
    post("/accept", { name: $("a-name").value, email: $("a-email").value, org: $("a-org").value,
      agreed: $("a-agree").checked, contentHash: data.contentHash })
      .then(function (r) { flash("Accepted. Your receipt is below.", "ok"); data.canAccept = false; showReceipt(r); $("banner").textContent = ""; })
      .catch(function (e) { flash("Not accepted: " + e.message, "bad"); })
      .then(function () { btn.disabled = false; });
  });

  fetch(base + "/data").then(function (r) {
    return r.json().then(function (j) { if (!r.ok) throw new Error(j.error || r.statusText); return j; });
  }).then(function (j) {
    data = j; render();
    // The open is recorded by this script, not by fetching the page, so a link
    // preview that only downloads the page is not counted. Never in preview.
    if (!j.preview) post("/opened", {}).catch(function () {});
  }).catch(function (e) { flash(e.message, "bad"); });
})();
