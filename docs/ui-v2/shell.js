// Shared sidebar + top bar for the mocks. Usage: <body data-on="home">. Labels match the app on main (2026-11-09).
(function(){
 const on=document.body.dataset.on;
 const nav=(k,i,l,c)=>`<a class="${k===on?"on":""}" style="--hue:var(--c-${k})"><span class="nt"><i data-i="${i}" data-s="17"></i></span>${l}${c?`<span class="count">${c}</span>`:""}</a>`;
 const side=`<aside class="side"><div class="brand"><div class="brand-mark"><i data-i="router" data-s="20"></i></div><b>OpenManage</b></div>
 <div class="nav-group">Overview</div><nav class="nav">${nav("home","house","Home")}${nav("devices","router","Devices",4)}${nav("map","map-pinned","Map")}${nav("usage","chart-column","Usage")}</nav>
 <div class="nav-group">Manage</div><nav class="nav">${nav("firmware","download","Firmware updates",1)}${nav("wifi","wifi","Wi-Fi")}${nav("people","users","People")}${nav("activity","history","Activity")}${nav("settings","settings","Settings")}</nav>
 <div class="side-foot"><b>Free and open source</b><small>Help keep OpenManage going</small><div class="row"><span class="btn sm" style="color:#ff5e5b">Ko-fi</span><span class="btn sm" style="color:#2e90fa">PayPal</span></div></div></aside>`;
 const top=`<header class="top"><div class="search"><i data-i="search" data-s="16"></i>Search devices, clients, settings<kbd>/</kbd></div><div class="sp"></div>
 <span class="icon-btn" title="Theme"><i data-i="moon" data-s="18"></i></span><span class="icon-btn" title="Needs you" style="color:var(--bad)"><i data-i="bell" data-s="18"></i><span class="dot"></span></span>
 <span class="me"><span class="avatar">NJ</span><span><b>Nishant</b><small>Administrator</small></span><i data-i="chevron-down" data-s="16"></i></span></header>`;
 const shell=document.createElement("div");shell.className="shell";shell.innerHTML=side+`<div class="main">${top}<main class="content"></main></div>`;
 const page=document.getElementById("page");shell.querySelector(".content").append(...page.childNodes);page.replaceWith(shell);
})();
