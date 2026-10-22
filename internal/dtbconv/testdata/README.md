These fixtures are flattened hardware descriptions, without executable firmware.
They are deliberately kept as real DTBs rather than fabricated board trees.

- `kinhank-k36-emuelec.dtb`: Kinhank K36 factory EmuELEC, copied unchanged from
  `/andr36oid/work/clone-dtbs/kinhank-k36-emuelec/rk3326-evb-lp3-v12-linux.dtb`.
  Captured 2026-10-12. The stock hardware description has the K36/L35 panel and
  an early 2353 mAh battery table. The collection supplies no separate license.
- `rx6h-emuelec.dtb`: RX6H factory EmuELEC,
  `/andr36oid/work/clone-dtbs/rf3700kg3sa-rx6h-emuelec/rf3700kg3sa_boe.dtb`.
- `andr36oid-k36-panel1.dtb`: unchanged
  `Experimental/EE-K36-Panel1/rk3326-r36s-android.dtb` from the BOOT of
  `andr36oid-20261022-1733-rk3326.img.gz`, built from the andr36oid Linux device
  trees. Its own-profile match must be exact regardless of file serialization.
- `unrelated-rk3399.dtb`: Rockchip RK3399 reference board, from the existing
  r36s kernel output's `rk3399-evb-ind-lpddr4-android.dtb`. Linux device tree;
  intentionally a different SoC, not a handheld profile.
- `rocknix-r36s.dtb`: real ROCKNIX `rk3326-gameconsole-r36s.dtb` from the local
  read-only collection `/andr36oid/work/tmp/rocknix1/`. Uses the mainline
  `gameconsole,r36s-panel` / `sitronix,st7703` panel binding, with timings and
  initialization in the panel driver instead of the DTB. Reuses the
  `odroidgo3-joypad` binding, an important classification regression case.

The compressed andr36oid bases in `../bases` remain additional real fixtures;
`../bases/SOURCES.txt` records their kernel sources. The stock fixtures are
hardware facts from the user-provided collection. No vendor software, card
images, keys, or serial-number captures are included.
