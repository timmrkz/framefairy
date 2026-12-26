<script lang="ts" module>
  // What stands under the account's name, which the search over the
  // settings reads too, and the page the account is made on after it, as a
  // link.
  import type { Account as Shown } from "../lib/api";
  export function accountLine(a: Shown): { text: string; link: string } {
    if (a.connected) return { text: a.name || "Connected", link: "" };
    return { text: `Not connected. Get the ${a.service === "youtube" ? "client" : "token"} at `, link: a.keysAt };
  }
</script>

<script lang="ts">
  // The row of an account shorts are uploaded to, in the settings: YouTube
  // takes a client ID, a client secret and a sign-in in the browser,
  // Instagram takes a token. Like an API key, see ApiKey.svelte, what is
  // typed goes in the keychain and nowhere else, and only once the service
  // took it, so what it refuses is said here, where it was typed.
  import { api, errorText, type Account } from "../lib/api";
  import Busy from "./Busy.svelte";
  import Confirm from "./Confirm.svelte";
  import Icon from "./Icon.svelte";
  import Marked from "./Marked.svelte";

  let { account, onchange }: { account: Account; onchange?: () => unknown } = $props();

  const youtube = $derived(account.service === "youtube");
  const line = $derived(accountLine(account));

  let clientId = $state("");
  let clientSecret = $state("");
  let token = $state("");
  let connecting = $state(false);
  // Why the service refused what was typed, until it is typed again.
  let refused = $state("");
  let first = $state<HTMLInputElement>();
  let shaking = $state(false);
  let removing = $state(false);

  const typed = $derived(youtube ? !!clientId.trim() && !!clientSecret.trim() : !!token.trim());

  async function connect() {
    connecting = true;
    refused = "";
    try {
      await api.connectAccount(account.service, { clientId, clientSecret, token });
    } catch (err) {
      refused = errorText(err);
      shaking = false;
      requestAnimationFrame(() => {
        shaking = true;
        first?.focus();
        first?.select();
      });
    }
    connecting = false;
    await onchange?.();
    if (account.connected && !refused) clientId = clientSecret = token = "";
  }

  async function remove() {
    removing = false;
    refused = "";
    try {
      await api.disconnectAccount(account.service);
    } catch (err) {
      refused = errorText(err);
    }
    await onchange?.();
  }

  const onkeydown = (e: KeyboardEvent) => {
    if (e.key === "Enter" && typed && !refused && !connecting) void connect();
  };
</script>

{#snippet field(label: string, placeholder: string, get: () => string, set: (v: string) => void, secret: boolean, at: number)}
  <input
    class="key shakes"
    class:shaking
    onanimationend={() => (shaking = false)}
    type={secret ? "password" : "text"}
    {@attach (node) => {
      if (at === 0) first = node as HTMLInputElement;
    }}
    bind:value={get, set}
    oninput={() => (refused = "")}
    {placeholder}
    aria-label="{account.title} {label}"
    title="It goes in the keychain and nowhere else"
    autocomplete="off"
    spellcheck="false"
    disabled={connecting}
    {onkeydown}
  />
{/snippet}

<div class="item">
  <span class="mark" class:ok={account.connected && !refused} class:err={!!refused} aria-hidden="true">
    {#if refused}<Icon name="warn" />{:else if account.connected}<Icon name="check" />{/if}
  </span>
  <div class="words">
    <span class="head"><Marked text={account.title} /></span>
    <span class="small line" class:muted={!refused} class:error={!!refused} title={refused || undefined}>
      {#if refused}{refused}{:else if connecting && youtube}Sign in in the browser.{:else}<Marked text={line.text} kind="line" />{#if line.link}<button
            class="link"
            title="Opens the page where {account.title} makes it"
            onclick={() => api.openAccountPage(account.service).catch(() => {})}><Marked text={line.link} kind="line" /></button
          >.{/if}{/if}
    </span>
  </div>
  {#if account.connected}
    <button
      class="quiet danger bin"
      title="Remove the account from this machine"
      aria-label="Remove the {account.title} account"
      aria-haspopup="dialog"
      disabled={connecting}
      onclick={() => (removing = true)}
    >
      <Icon name="trash" />
    </button>
  {:else if youtube}
    {@render field("client ID", "Client ID", () => clientId, (v) => (clientId = v), false, 0)}
    {@render field("client secret", "Client secret", () => clientSecret, (v) => (clientSecret = v), true, 1)}
  {:else}
    {@render field("token", "EAA...", () => token, (v) => (token = v), true, 0)}
  {/if}
  {#if connecting && youtube}
    <button class="act" title="Stop waiting for the browser" onclick={() => api.cancelConnecting()}><Busy />Cancel</button>
  {:else if account.connected && youtube}
    <button class="act" title="Sign in in the browser once more, when YouTube signed this machine out" onclick={connect}
      >Sign in again</button
    >
  {:else if !account.connected}
    <button class="act" disabled={connecting || !typed || !!refused} onclick={connect}>
      {#if connecting}<Busy />{/if}
      {connecting ? "Checking" : "Connect"}
    </button>
  {/if}
</div>

{#if removing}
  <Confirm title="Remove the {account.title} account?" oncancel={() => (removing = false)}>
    <p>
      What opens {account.name || "it"} leaves this machine's keychain, and shorts scheduled for {account.title}
      {account.keeps ? "that are not there yet" : ""} wait until it is connected again. What is online stays online.
    </p>
    {#snippet actions()}
      <button onclick={() => (removing = false)}>Cancel</button>
      <button class="danger" onclick={remove}>Remove</button>
    {/snippet}
  </Confirm>
{/if}

<style>
  .act {
    flex: none;
  }

  .key {
    width: 150px;
    flex: none;
  }

  .bin {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: var(--control-h);
    padding: 0;
    flex: none;
  }

  .line {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
</style>
