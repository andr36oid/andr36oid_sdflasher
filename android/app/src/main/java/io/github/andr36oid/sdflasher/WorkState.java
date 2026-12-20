package io.github.andr36oid.sdflasher;

import android.content.Context;
import android.content.Intent;
import android.os.Build;
import io.github.andr36oid.bindings.mobile.Mobile;
import io.github.andr36oid.bindings.mobile.Session;
import java.io.File;
import java.util.List;
import org.json.JSONObject;

final class WorkState {
  interface Work {
    void run() throws Exception;
  }

  static volatile Session engine;
  static volatile JSONObject appUpdate;
  static boolean updateCheckStarted, updateShown;
  static volatile JSONObject image, card, progress, plan, speed;
  static volatile org.json.JSONArray bootloaderOffers;
 static volatile JSONObject bootOptionsOffer;
 static volatile String bootChain="standard",sleepFirmware="image";
 static volatile boolean forceBootOptions;
  static volatile boolean bootloaderLookup, bootloaderFailed, choosingBootloaderCard;
  static volatile JSONObject bootloaderInfo;
  static volatile UsbCard bootloaderTarget;
  static volatile String bootloaderChoice = "image";
  static synchronized void lookupBootloaders() {
    if (bootloaderLookup) return;
    bootloaderLookup = true;
    new Thread(() -> {
      try { bootOptionsOffer=new JSONObject(engine.bootOptionsOffers());bootloaderOffers=bootOptionsOffer.optJSONArray("builds");bootloaderFailed=bootOptionsOffer.optBoolean("builds_failed"); }
      catch (Exception e) { bootloaderFailed = true; bootloaderChoice = "image"; }
      revision++;
    }, "bootloader-builds").start();
  }
  static JSONObject bootloaderOptions() throws Exception {
    JSONObject choice = new JSONObject().put("choice", bootloaderChoice);
    if (!"image".equals(bootloaderChoice) || !"standard".equals(bootChain)
        || !"image".equals(sleepFirmware)) {
      choice.put("chain", bootChain).put("sleep", sleepFirmware);
    }
    if (forceBootOptions) {
      choice.put("force_boot_options", true);
    }
    if (!"image".equals(bootloaderChoice) && bootloaderOffers != null) {
      for (int n = 0; n < bootloaderOffers.length(); n++) {
        JSONObject build = bootloaderOffers.getJSONObject(n);
        if (bootloaderChoice.equals(build.optString("choice"))) {
          choice.put("build", build);
        }
      }
    }
    return choice;
  }
  static volatile boolean choosingDTBCard, dtbSourcePending,dtbMessagePending;
 static volatile String dtbMessageTitle="",dtbMessageBody="";
  static volatile JSONObject dtbCardInfo, dtbPreview, dtbOnlineOffer;
  static volatile UsbCard dtbTarget;
  static volatile String dtbIdentity="",dtbFile="",dtbRequest="",dtbLookupKey="";
  static synchronized void lookupImageDTBs() {
    if(image==null||busy)return;
    String key=image.optString("sha256")+image.optString("path");if(key.equals(dtbLookupKey))return;dtbLookupKey=key;
    new Thread(()->{try{JSONObject offer=new JSONObject(engine.findImageDTBs());if(image!=null&&key.equals(image.optString("sha256")+image.optString("path"))){dtbOnlineOffer=offer;revision++;}}catch(Exception ignored){}},"device-tree-set").start();
  }
  // The game systems on offer for the loaded image ({"default", "systems"}, see
  // Session.GuestOffers), the one chosen ("none" for none), whether the user chose it
  // (else the first that can go on the card is preselected), and whether the chosen
  // one fits the card.
  static volatile JSONObject guestOffers;
  static volatile String guestChoice = "dArkOS";
  static volatile boolean guestChosen, guestFits = true, guestLooking;
  private static JSONObject guestLookupImage;
  static volatile JSONObject hotfixOffer;
  static volatile org.json.JSONArray hotfixResults;
  static volatile String hotfixMessage = "";
  static volatile boolean hotfixAfterFlash;
  static volatile boolean choosingHotfixCard;
  static volatile UsbCard hotfixTarget;
  static String hotfixCompletion = "", hotfixCompletionMessage = "", hotfixCompletionNote = "";
  static volatile org.json.JSONArray releases;
  static volatile String reviewOptions = "";
  static volatile boolean reviewReady = false;
  static volatile UsbCard selected, pendingReader;
  static volatile List<UsbCard> discovered;
  static volatile String identity = "",
      profile = "",
      custom = "",
      error = "",
      message = "",
      // shown under message when the work is done (the AUTOAPK note after an install)
      note = "",
      result = "";
  static volatile boolean customAccepted = false, update = false, noROMs = false, busy = false;
  // seconds the card reader has not answered a call (0: responding); from the USB watchdog
  static volatile int stall = 0;
  // a write is running that engine.cancel() can stop; downloading: it is still
  // downloading the game system (nothing written yet)
  static volatile boolean cancelable = false, downloading = false;
  // Android size for a new card in GiB, 0: the recommended size
  static volatile int userdataGiB = 0;
  // a different system image (GSI) copied into app storage, "" for andr36oid's own
  static volatile String system = "", systemName = "";
  static volatile boolean systemAccepted = false;
  // experimental profiles whose warning was agreed to
  static final java.util.Set<String> experimentalOK =
      java.util.Collections.synchronizedSet(new java.util.HashSet<>());

  static void clearSystem() {
    if (!system.isEmpty()) new java.io.File(system).delete();
    system = "";
    systemName = "";
    systemAccepted = false;
  }

  // The console's own DTB: converted while writing (convert_dtb). conversion is
  // the preview the user still has to accept; conversionRefused its reason.
  static volatile boolean convertDTB = false;
  static volatile JSONObject conversion;
  static volatile String conversionPath = "", conversionRefused = "";
  static volatile long revision = 0;
  static volatile int step = 0;
  static Work pending;
  static boolean usbJob;

  static volatile String localApps = "";

  static boolean needsLocalApps() {
    if (image == null || !localApps.isEmpty() || image.optString("source").startsWith("https://")) return false;
    JSONObject facts = image.optJSONObject("facts");
    return facts != null && "zip".equals(facts.optString("autoapk"));
  }

  static void clearImage() {
    if (!localApps.isEmpty()) new java.io.File(localApps).delete();
    localApps = "";
    image = null;
 dtbLookupKey="";dtbOnlineOffer=null;
    guestOffers = null;
    guestLooking = false;
    guestLookupImage = null;
    profile = "";
    custom = "";
    customAccepted = false;
    convertDTB = false;
    conversion = null;
    revision++;
  }

  static void autoProfile() {
    if (image == null) return;
    String detected = card == null ? "" : card.optString("profile");
    String preferred =
        !detected.isEmpty() ? detected : profile.isEmpty() ? "Panels/Panel4" : profile;
    org.json.JSONArray profiles = image.optJSONArray("profiles");
    profile = "";
    if (profiles != null)
      for (int n = 0; n < profiles.length(); n++)
        if (profiles.optJSONObject(n).optString("id").equals(preferred)) {
          profile = preferred;
          return;
        }
  }

  // Optional catalog lookup, once per loaded image, like the desktop flasher.
  // It neither blocks the UI nor turns a network failure into an image failure.
  static synchronized void lookupGuestOffer() {
    if (image == null || busy || update || guestLookupImage == image) return;
    JSONObject expected = image;
    guestLookupImage = expected;
    guestLooking = true;
    new Thread(
            () -> {
              JSONObject offers = null;
              try {
                String value = engine.guestOffers();
                if (!value.isEmpty()) offers = new JSONObject(value);
              } catch (Exception ignored) {
              }
              if (image == expected) {
                guestOffers = offers;
                guestLooking = false;
                revision++;
              }
            },
            "guest-offer")
        .start();
  }

  // The offer of system id, null when it is not listed.
  static JSONObject guestOffer(String id) {
    JSONObject offers = guestOffers;
    org.json.JSONArray list = offers == null ? null : offers.optJSONArray("systems");
    if (list != null)
      for (int n = 0; n < list.length(); n++)
        if (list.optJSONObject(n).optString("system").equals(id)) return list.optJSONObject(n);
    return null;
  }

  // Whether the system of offer fits the selected card next to Android with the
  // storage choices; true while no card or image is chosen yet.
  static boolean guestFitsCard(JSONObject offer) {
    UsbCard card = selected;
    JSONObject im = image;
    if (card == null || im == null) return true;
    try {
      Mobile.storageLayoutForImage(
          im.toString(), card.bytes, userdataGiB, noROMs, offer.optLong("partition_bytes"));
      return true;
    } catch (Exception e) {
      return false;
    }
  }

  // While the user hasn't chosen: the first system that can go on the card (one that
  // is ready and fits it), dArkOS when it can; none when no system can, as on the
  // desktop.
  static void guestDefault() {
    if (guestChosen) return;
    JSONObject offers = guestOffers;
    org.json.JSONArray list = offers == null ? null : offers.optJSONArray("systems");
    // still looking: the default stays selected until the list is there
    guestChoice = offers == null && guestLooking ? "dArkOS" : "none";
    if (list != null)
      for (int n = 0; n < list.length(); n++) {
        JSONObject offer = list.optJSONObject(n);
        if (offer != null
            && !offer.optBoolean("opt_in")
            && "ready".equals(offer.optString("state"))
            && guestFitsCard(offer)) {
          guestChoice = offer.optString("system");
          return;
        }
      }
  }

  // The chosen system when it can go on the card, null for none.
  static JSONObject guestSelected() {
    if (update || "none".equals(guestChoice) || !guestFits) return null;
    JSONObject o = guestOffer(guestChoice);
    return o != null && "ready".equals(o.optString("state")) ? o : null;
  }

  // A system is chosen that can't go on the card (yet): the card isn't written until
  // the user chooses another one or none.
  static boolean guestBlocked() {
    return !update && (guestLooking || guestOffers != null) && !"none".equals(guestChoice) && guestSelected() == null;
  }

  static void prepareGuest(String input) throws Exception {
    JSONObject options = new JSONObject(input);
    String system = options.optString("guest_system", "none");
    if (!"install".equals(options.optString("mode")) || "none".equals(system)) return;
    try {
      engine.downloadGuestSystem(system, WorkState::guestEvent);
    } finally {
      progress = null;
      revision++;
    }
  }

  static void guestEvent(String event) {
    try {
      JSONObject p = new JSONObject(event);
      p.put("guest", true);
      event(p.toString());
    } catch (Exception ignored) {
    }
  }

  // Download is the first half, unpack the second; other operations keep the
  // existing whole-bar progress. The per-event marker survives a UI refresh.
  static int progressValue(String phase, long done, long total, boolean guest) {
    if (total <= 0) return 0;
    double fraction = Math.max(0, Math.min(1, (double) done / total));
    return (int) (guest ? ("unpack".equals(phase) ? 500 : 0) + 500 * fraction : 1000 * fraction);
  }

  static synchronized void checkAppUpdate() {
    if (updateCheckStarted) return;
    updateCheckStarted = true;
    new Thread(
            () -> {
              try {
                String value = Mobile.checkAppUpdate(BuildConfig.VERSION_NAME);
                if (!value.isEmpty()) appUpdate = new JSONObject(value);
              } catch (Exception ignored) {
              }
            },
            "app-update-check")
        .start();
  }

  static synchronized void init(Context context) throws Exception {
    if (engine == null)
      engine =
          Mobile.newSession(
              new File(context.getFilesDir(), "images-and-recovery").getAbsolutePath());
    UsbCard.Connection.stallListener =
        seconds -> {
          stall = seconds;
          revision++;
        };
  }

  static synchronized void start(Context context, boolean usb, Work work) {
    if (busy) return;
    busy = true;
    error = "";
    message = "Working...";
    note = "";
    result = "";
    progress = null;
    plan = null;
    pending = work;
    usbJob = usb;
    stall = 0;
    cancelable = false;
    revision++;
    Intent intent = new Intent(context, FlashService.class);
    try {
      if (Build.VERSION.SDK_INT >= 26) context.startForegroundService(intent);
      else context.startService(intent);
    } catch (RuntimeException e) {
      busy = false;
      pending = null;
      error = e.getMessage();
      revision++;
    }
  }

  static void event(String event) {
    try {
      JSONObject p = new JSONObject(event);
      if (p.has("speed")) {
        speed = p.getJSONObject("speed");
        return;
      }
      progress = p;
      if (progress.has("plan")) plan = progress.getJSONObject("plan");
      revision++;
    } catch (Exception ignored) {
    }
  }

  static JSONObject options() throws Exception {
    return new JSONObject()
        .put("identity", identity)
        .put("fingerprint", card.getString("fingerprint"))
        .put("mode", update ? "update" : "install")
        .put("profile", profile)
        .put("no_roms", noROMs)
        .put("guest_system", guestSelected() == null ? "none" : guestChoice)
        .put("bootloader", card.optBoolean("data_card") ? JSONObject.NULL : bootloaderOptions())
        .put("userdata_gib", update || noROMs ? 0 : userdataGiB)
        .put("custom", custom)
        .put("custom_accepted", customAccepted)
        .put("convert_dtb", convertDTB)
        .put("system", system)
        .put("system_accepted", systemAccepted);
  }
}
