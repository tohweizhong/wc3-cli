# Example Benchmark Guide: 4v4 Orc Headhunter / Berserker

An example benchmark and tempo guide showing how to pair a folder of reference `.w3g` replays ([replays/4v4-orc-hh/](replays/4v4-orc-hh/)) with a generated timing baseline ([4v4-orc-hh.json](4v4-orc-hh.json)).

Inspect live P25 / median / P75 timings directly from the JSON (single source of truth):
```sh
wc3 benchmark show benchmarks/4v4-orc-hh.json
```

Compare any match against this example baseline:
```sh
wc3 compare --a YourName --baseline benchmarks/4v4-orc-hh.json
```

---

## Key Power Spikes & Tempo Windows

In 4v4, fast-tech Orc Headhunter/Berserker (with any hero order: Far Seer, Blademaster, Tauren Chieftain, or Shadow Hunter) wins by hitting **sharp tech-and-upgrade spikes** before greedy opponents' expansions or late Tier 3 armies pay off.

1. **Hero 1 Map Tempo (`~02:05–02:15`):** Drop Altar right after queueing initial Peons (`~00:04–00:08`) so Hero 1 pops cleanly with your first 1–2 Headhunters to contest early creeps or pressure workers.
2. **Fast Tier 2 + 2nd Hero + 6–8 Headhunters (`05:15–06:15`):** Avoid premature Burrows so Barracks stays cycling nonstop through Tier 2. Once `Stronghold`, 2nd Hero (commonly Shadow Hunter), and Voodoo Lounge (Scroll of Speed + Healing Salves) are online, coordinate with an ally to punish exposed natural expansions.
3. **The Main Push — Berserker Upgrade (`Robk`) + Force Multiplier (`08:00–09:00`):** Queue `Robk` as soon as `Fortress` completes, paired with at least one multiplier (Kodo War Drums, `+1` Ranged Weapons, Shaman Bloodlust, or Witch Doctor Healing Ward/Stasis Trap) plus Scroll of Speed. Rally 10–14 Berserkers right as `Robk` finishes to force a decisive fight or break an expansion.
4. **Transition / Closing Spike (`09:30–11:30`):** On 1 base, buy a **Tiny Great Hall (`tgrh`)** as `Fortress` completes and drop it *behind* your Berserker push so your economy doesn't stall at 12–14 minutes; add a 3rd Hero (e.g. Tauren Chieftain), Orb of Lightning, and Batriders as needed.
