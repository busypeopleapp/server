# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/en/1.0.0/)
and this project adheres to [Semantic Versioning](http://semver.org/spec/v2.0.0.html).

<a name="unreleased"></a>

## [Unreleased]

<a name="v1.21.0"></a>

## [v1.21.0] - 2027-01-02

### Docs

#### documentation
- changelog of v1.21.0 ([0f31c5c](https://github.com/busypeopleapp/server/commit/0f31c5cb06253411fbfc64e1b896a96e18b10b2e))
- add a banner to the README ([#92](https://github.com/busypeopleapp/server/issues/92)) ([ff514fa](https://github.com/busypeopleapp/server/commit/ff514faff2be103a05155742f20b71461444b643))

### Feat

#### database
- let bots work with files in messages, descriptions and comments ([#88](https://github.com/busypeopleapp/server/issues/88)) ([8c83a3d](https://github.com/busypeopleapp/server/commit/8c83a3d0afcc002dc28048421093c30d2f6492f3))

#### documentation
- let bots work with files in messages, descriptions and comments ([#88](https://github.com/busypeopleapp/server/issues/88)) ([8c83a3d](https://github.com/busypeopleapp/server/commit/8c83a3d0afcc002dc28048421093c30d2f6492f3))

#### foundation
- let bots work with files in messages, descriptions and comments ([#88](https://github.com/busypeopleapp/server/issues/88)) ([8c83a3d](https://github.com/busypeopleapp/server/commit/8c83a3d0afcc002dc28048421093c30d2f6492f3))
- let bots put icons on their buttons and dim their messages ([#90](https://github.com/busypeopleapp/server/issues/90)) ([2bbd516](https://github.com/busypeopleapp/server/commit/2bbd516b8558504a7623f69cbb3508ac6e535c38))

#### translations
- let bots work with files in messages, descriptions and comments ([#88](https://github.com/busypeopleapp/server/issues/88)) ([8c83a3d](https://github.com/busypeopleapp/server/commit/8c83a3d0afcc002dc28048421093c30d2f6492f3))

### Fix

#### documentation
- write the logs to stdout ([#93](https://github.com/busypeopleapp/server/issues/93)) ([d4bed92](https://github.com/busypeopleapp/server/commit/d4bed924ea952ad78798f58c54bdb9e14c9c86ec))
- keep workspaces subscribed when opening a socket fails ([#89](https://github.com/busypeopleapp/server/issues/89)) ([eaa728f](https://github.com/busypeopleapp/server/commit/eaa728fc071e83f869a6c57b7168c39617c71d18))

#### foundation
- write the logs to stdout ([#93](https://github.com/busypeopleapp/server/issues/93)) ([d4bed92](https://github.com/busypeopleapp/server/commit/d4bed924ea952ad78798f58c54bdb9e14c9c86ec))
- keep workspaces subscribed when opening a socket fails ([#89](https://github.com/busypeopleapp/server/issues/89)) ([eaa728f](https://github.com/busypeopleapp/server/commit/eaa728fc071e83f869a6c57b7168c39617c71d18))
- refuse the buttons of a bot removed from the chat ([#91](https://github.com/busypeopleapp/server/issues/91)) ([3701d13](https://github.com/busypeopleapp/server/commit/3701d13dcba7bbb87d7d66d2b2ea0a925a4e625e))

<a name="v1.20.0"></a>

## [v1.20.0] - 2026-12-31

### Ci

#### documentation
- tag all the Go SDKs with the server's version ([#85](https://github.com/busypeopleapp/server/issues/85)) ([060ac39](https://github.com/busypeopleapp/server/commit/060ac39f674a077c765536b4a5d6f5918910c4a4))

#### foundation
- tag all the Go SDKs with the server's version ([#85](https://github.com/busypeopleapp/server/issues/85)) ([060ac39](https://github.com/busypeopleapp/server/commit/060ac39f674a077c765536b4a5d6f5918910c4a4))

#### tooling
- tag all the Go SDKs with the server's version ([#85](https://github.com/busypeopleapp/server/issues/85)) ([060ac39](https://github.com/busypeopleapp/server/commit/060ac39f674a077c765536b4a5d6f5918910c4a4))

### Docs

#### documentation
- changelog of v1.20.0 ([d4f1309](https://github.com/busypeopleapp/server/commit/d4f13096c3b2925c1cfecce03a74669453b84738))

### Feat

#### database
- tell AI apps which task or page a reminder comes from ([#84](https://github.com/busypeopleapp/server/issues/84)) ([1758057](https://github.com/busypeopleapp/server/commit/1758057e91d698174c3bf105f9ce4bdb1226faa8))
- let bots ask people with forms, from the buttons of their messages ([#86](https://github.com/busypeopleapp/server/issues/86)) ([eb633bb](https://github.com/busypeopleapp/server/commit/eb633bbe08151bdeb1e014a806391ee81964f753))

#### documentation
- tell AI apps which task or page a reminder comes from ([#84](https://github.com/busypeopleapp/server/issues/84)) ([1758057](https://github.com/busypeopleapp/server/commit/1758057e91d698174c3bf105f9ce4bdb1226faa8))
- let bots ask people with forms, from the buttons of their messages ([#86](https://github.com/busypeopleapp/server/issues/86)) ([eb633bb](https://github.com/busypeopleapp/server/commit/eb633bbe08151bdeb1e014a806391ee81964f753))
- let bots create, edit and list tasks with the integration SDK ([#87](https://github.com/busypeopleapp/server/issues/87)) ([8af8916](https://github.com/busypeopleapp/server/commit/8af89161c1a61a6181689746461668720232df00))

#### foundation
- tell AI apps which task or page a reminder comes from ([#84](https://github.com/busypeopleapp/server/issues/84)) ([1758057](https://github.com/busypeopleapp/server/commit/1758057e91d698174c3bf105f9ce4bdb1226faa8))
- let bots ask people with forms, from the buttons of their messages ([#86](https://github.com/busypeopleapp/server/issues/86)) ([eb633bb](https://github.com/busypeopleapp/server/commit/eb633bbe08151bdeb1e014a806391ee81964f753))
- let bots create, edit and list tasks with the integration SDK ([#87](https://github.com/busypeopleapp/server/issues/87)) ([8af8916](https://github.com/busypeopleapp/server/commit/8af89161c1a61a6181689746461668720232df00))

#### tooling
- let bots ask people with forms, from the buttons of their messages ([#86](https://github.com/busypeopleapp/server/issues/86)) ([eb633bb](https://github.com/busypeopleapp/server/commit/eb633bbe08151bdeb1e014a806391ee81964f753))

#### translations
- let bots ask people with forms, from the buttons of their messages ([#86](https://github.com/busypeopleapp/server/issues/86)) ([eb633bb](https://github.com/busypeopleapp/server/commit/eb633bbe08151bdeb1e014a806391ee81964f753))

<a name="v1.19.0"></a>

## [v1.19.0] - 2026-12-30

### Docs

#### documentation
- changelog of v1.19.0 ([55f9cd8](https://github.com/busypeopleapp/server/commit/55f9cd8f0f0cd2089e897d2a136de73fc50d6f52))

### Feat

#### foundation
- give reminders a description, and list those of comments ([#83](https://github.com/busypeopleapp/server/issues/83)) ([7a5c449](https://github.com/busypeopleapp/server/commit/7a5c4493cca8ec8c79fd03747d9d2ec8e2d191cc))

### Fix

#### foundation
- read int parameters at their own size ([#82](https://github.com/busypeopleapp/server/issues/82)) ([38737af](https://github.com/busypeopleapp/server/commit/38737af6c086cc90b7e5a64a1ef0db2f36c78f7b))

<a name="v1.18.0"></a>

## [v1.18.0] - 2026-12-29

### Ci
- run CodeQL once a day ([#80](https://github.com/busypeopleapp/server/issues/80)) ([cec63ca](https://github.com/busypeopleapp/server/commit/cec63ca35a5d352d44c06a90ae134688c5627d39))
- scan the generated code with CodeQL too ([#79](https://github.com/busypeopleapp/server/issues/79)) ([2bd63c5](https://github.com/busypeopleapp/server/commit/2bd63c5b9c2716d60eed354aacda715f96c102ad))

### Docs

#### documentation
- changelog of v1.18.0 ([f9493d8](https://github.com/busypeopleapp/server/commit/f9493d896e2f779b3a4c27d357d4a1569891db95))

### Feat

#### database
- let a SaaS add an integration to a workspace it manages ([#81](https://github.com/busypeopleapp/server/issues/81)) ([c99bcf7](https://github.com/busypeopleapp/server/commit/c99bcf75a4ef20897d5b425bb714bf7452f68e23))

#### documentation
- let a SaaS add an integration to a workspace it manages ([#81](https://github.com/busypeopleapp/server/issues/81)) ([c99bcf7](https://github.com/busypeopleapp/server/commit/c99bcf75a4ef20897d5b425bb714bf7452f68e23))

#### foundation
- let a SaaS add an integration to a workspace it manages ([#81](https://github.com/busypeopleapp/server/issues/81)) ([c99bcf7](https://github.com/busypeopleapp/server/commit/c99bcf75a4ef20897d5b425bb714bf7452f68e23))

#### translations
- let a SaaS add an integration to a workspace it manages ([#81](https://github.com/busypeopleapp/server/issues/81)) ([c99bcf7](https://github.com/busypeopleapp/server/commit/c99bcf75a4ef20897d5b425bb714bf7452f68e23))

### Fix

#### documentation
- keep errors, guest answers and sessions out of the browsers' caches ([#78](https://github.com/busypeopleapp/server/issues/78)) ([b430022](https://github.com/busypeopleapp/server/commit/b43002209f85c44b6ddd96de490cf355f93c811d))

#### foundation
- keep errors, guest answers and sessions out of the browsers' caches ([#78](https://github.com/busypeopleapp/server/issues/78)) ([b430022](https://github.com/busypeopleapp/server/commit/b43002209f85c44b6ddd96de490cf355f93c811d))

<a name="v1.17.0"></a>

## [v1.17.0] - 2026-12-29

### Docs

#### documentation
- changelog of v1.17.0 ([9f6dfd0](https://github.com/busypeopleapp/server/commit/9f6dfd014952f5088d48829185693c2f45761e38))

### Feat

#### documentation
- keep asking for the calls of a bot that starts, server by server ([#77](https://github.com/busypeopleapp/server/issues/77)) ([69798c4](https://github.com/busypeopleapp/server/commit/69798c4888af8b5661c13a2966840ad5ce0a39bf))

#### foundation
- keep asking for the calls of a bot that starts, server by server ([#77](https://github.com/busypeopleapp/server/issues/77)) ([69798c4](https://github.com/busypeopleapp/server/commit/69798c4888af8b5661c13a2966840ad5ce0a39bf))

<a name="v1.16.0"></a>

## [v1.16.0] - 2026-12-29

### Docs

#### documentation
- changelog of v1.16.0 ([b0d60a1](https://github.com/busypeopleapp/server/commit/b0d60a1f70239410374c37556d28f72964f63e73))

### Feat

#### database
- add buttons to the messages of bots, and bots that only send messages ([#76](https://github.com/busypeopleapp/server/issues/76)) ([0665bb0](https://github.com/busypeopleapp/server/commit/0665bb024b431c3e5648dc614064c6e9a0a791b6))

#### documentation
- add buttons to the messages of bots, and bots that only send messages ([#76](https://github.com/busypeopleapp/server/issues/76)) ([0665bb0](https://github.com/busypeopleapp/server/commit/0665bb024b431c3e5648dc614064c6e9a0a791b6))

#### foundation
- add buttons to the messages of bots, and bots that only send messages ([#76](https://github.com/busypeopleapp/server/issues/76)) ([0665bb0](https://github.com/busypeopleapp/server/commit/0665bb024b431c3e5648dc614064c6e9a0a791b6))

#### translations
- add buttons to the messages of bots, and bots that only send messages ([#76](https://github.com/busypeopleapp/server/issues/76)) ([0665bb0](https://github.com/busypeopleapp/server/commit/0665bb024b431c3e5648dc614064c6e9a0a791b6))

<a name="v1.15.0"></a>

## [v1.15.0] - 2026-12-29

### Docs

#### documentation
- changelog of v1.15.0 ([3629fad](https://github.com/busypeopleapp/server/commit/3629fadc24623d54d72e247c4f2f2ed3e38108a8))
- link the technical blog ([#74](https://github.com/busypeopleapp/server/issues/74)) ([bc1ac85](https://github.com/busypeopleapp/server/commit/bc1ac85c825fc7e851110b5da14b5a0bddf09056))

### Feat

#### database
- let integrations keep pages in their own folder and write them live ([#64](https://github.com/busypeopleapp/server/issues/64)) ([d28d569](https://github.com/busypeopleapp/server/commit/d28d56998d11511af5c0ff698946d619d2c6500a))
- let the bots of integrations listen to calls ([#63](https://github.com/busypeopleapp/server/issues/63)) ([026ac3b](https://github.com/busypeopleapp/server/commit/026ac3b77c74abf76b075b8ddd41b086f348fef9))

#### documentation
- let integrations keep pages in their own folder and write them live ([#64](https://github.com/busypeopleapp/server/issues/64)) ([d28d569](https://github.com/busypeopleapp/server/commit/d28d56998d11511af5c0ff698946d619d2c6500a))
- let the bots of integrations listen to calls ([#63](https://github.com/busypeopleapp/server/issues/63)) ([026ac3b](https://github.com/busypeopleapp/server/commit/026ac3b77c74abf76b075b8ddd41b086f348fef9))
- let integrations check the addresses the SDK connects to ([#71](https://github.com/busypeopleapp/server/issues/71)) ([ccf20c7](https://github.com/busypeopleapp/server/commit/ccf20c7fa3227c107083821742b799fb8c38c2c4))
- let integrations written with the Go SDK join calls and write pages ([#65](https://github.com/busypeopleapp/server/issues/65)) ([0bbd72e](https://github.com/busypeopleapp/server/commit/0bbd72eb0620c9421469748536ac8a49d0fd7605))
- apply the migrations with server migrate ([#62](https://github.com/busypeopleapp/server/issues/62)) ([1c256e3](https://github.com/busypeopleapp/server/commit/1c256e30388379eb35365193ab48c1d071440957))
- let admins open the settings of an integration ([#70](https://github.com/busypeopleapp/server/issues/70)) ([2679660](https://github.com/busypeopleapp/server/commit/26796606717c80f1e3d9b9e4278224d38183891c))
- tell integrations the language and time zone of members ([#69](https://github.com/busypeopleapp/server/issues/69)) ([aa908b5](https://github.com/busypeopleapp/server/commit/aa908b51c15057f4b325265fc17b5706553f16e8))
- let a bot refuse a call before joining it, and say why ([#68](https://github.com/busypeopleapp/server/issues/68)) ([7deba8f](https://github.com/busypeopleapp/server/commit/7deba8f69a4d57b3d19ed836fa06372099c93204))
- return an integration's logo with its preview ([#67](https://github.com/busypeopleapp/server/issues/67)) ([155b64f](https://github.com/busypeopleapp/server/commit/155b64f28b439993f0d2356df2d39e52c4e39264))

#### foundation
- let integrations keep pages in their own folder and write them live ([#64](https://github.com/busypeopleapp/server/issues/64)) ([d28d569](https://github.com/busypeopleapp/server/commit/d28d56998d11511af5c0ff698946d619d2c6500a))
- let the bots of integrations listen to calls ([#63](https://github.com/busypeopleapp/server/issues/63)) ([026ac3b](https://github.com/busypeopleapp/server/commit/026ac3b77c74abf76b075b8ddd41b086f348fef9))
- let integrations check the addresses the SDK connects to ([#71](https://github.com/busypeopleapp/server/issues/71)) ([ccf20c7](https://github.com/busypeopleapp/server/commit/ccf20c7fa3227c107083821742b799fb8c38c2c4))
- let integrations written with the Go SDK join calls and write pages ([#65](https://github.com/busypeopleapp/server/issues/65)) ([0bbd72e](https://github.com/busypeopleapp/server/commit/0bbd72eb0620c9421469748536ac8a49d0fd7605))
- apply the migrations with server migrate ([#62](https://github.com/busypeopleapp/server/issues/62)) ([1c256e3](https://github.com/busypeopleapp/server/commit/1c256e30388379eb35365193ab48c1d071440957))
- let admins open the settings of an integration ([#70](https://github.com/busypeopleapp/server/issues/70)) ([2679660](https://github.com/busypeopleapp/server/commit/26796606717c80f1e3d9b9e4278224d38183891c))
- tell integrations the language and time zone of members ([#69](https://github.com/busypeopleapp/server/issues/69)) ([aa908b5](https://github.com/busypeopleapp/server/commit/aa908b51c15057f4b325265fc17b5706553f16e8))
- let a bot refuse a call before joining it, and say why ([#68](https://github.com/busypeopleapp/server/issues/68)) ([7deba8f](https://github.com/busypeopleapp/server/commit/7deba8f69a4d57b3d19ed836fa06372099c93204))
- return an integration's logo with its preview ([#67](https://github.com/busypeopleapp/server/issues/67)) ([155b64f](https://github.com/busypeopleapp/server/commit/155b64f28b439993f0d2356df2d39e52c4e39264))

#### tooling
- let admins open the settings of an integration ([#70](https://github.com/busypeopleapp/server/issues/70)) ([2679660](https://github.com/busypeopleapp/server/commit/26796606717c80f1e3d9b9e4278224d38183891c))

#### translations
- let integrations keep pages in their own folder and write them live ([#64](https://github.com/busypeopleapp/server/issues/64)) ([d28d569](https://github.com/busypeopleapp/server/commit/d28d56998d11511af5c0ff698946d619d2c6500a))
- let the bots of integrations listen to calls ([#63](https://github.com/busypeopleapp/server/issues/63)) ([026ac3b](https://github.com/busypeopleapp/server/commit/026ac3b77c74abf76b075b8ddd41b086f348fef9))
- let admins open the settings of an integration ([#70](https://github.com/busypeopleapp/server/issues/70)) ([2679660](https://github.com/busypeopleapp/server/commit/26796606717c80f1e3d9b9e4278224d38183891c))
- tell integrations the language and time zone of members ([#69](https://github.com/busypeopleapp/server/issues/69)) ([aa908b5](https://github.com/busypeopleapp/server/commit/aa908b51c15057f4b325265fc17b5706553f16e8))
- let a bot refuse a call before joining it, and say why ([#68](https://github.com/busypeopleapp/server/issues/68)) ([7deba8f](https://github.com/busypeopleapp/server/commit/7deba8f69a4d57b3d19ed836fa06372099c93204))
- return an integration's logo with its preview ([#67](https://github.com/busypeopleapp/server/issues/67)) ([155b64f](https://github.com/busypeopleapp/server/commit/155b64f28b439993f0d2356df2d39e52c4e39264))

### Fix

#### database
- keep outbox messages and consumers through a broker outage ([#73](https://github.com/busypeopleapp/server/issues/73)) ([12a0efd](https://github.com/busypeopleapp/server/commit/12a0efded5a98d0b34da5cd35de86b01f7264f8d))
- keep the archive of a ready data export ([#72](https://github.com/busypeopleapp/server/issues/72)) ([ead00e2](https://github.com/busypeopleapp/server/commit/ead00e2d32552a2ce0bfc5a0e7336899fee870a7))

#### documentation
- keep outbox messages and consumers through a broker outage ([#73](https://github.com/busypeopleapp/server/issues/73)) ([12a0efd](https://github.com/busypeopleapp/server/commit/12a0efded5a98d0b34da5cd35de86b01f7264f8d))
- keep the archive of a ready data export ([#72](https://github.com/busypeopleapp/server/issues/72)) ([ead00e2](https://github.com/busypeopleapp/server/commit/ead00e2d32552a2ce0bfc5a0e7336899fee870a7))
- start the SDK's live writing from the page's latest version ([#66](https://github.com/busypeopleapp/server/issues/66)) ([8798520](https://github.com/busypeopleapp/server/commit/8798520f15646dd825b67f5fa45500f866f24fe9))

#### foundation
- keep outbox messages and consumers through a broker outage ([#73](https://github.com/busypeopleapp/server/issues/73)) ([12a0efd](https://github.com/busypeopleapp/server/commit/12a0efded5a98d0b34da5cd35de86b01f7264f8d))
- keep the archive of a ready data export ([#72](https://github.com/busypeopleapp/server/issues/72)) ([ead00e2](https://github.com/busypeopleapp/server/commit/ead00e2d32552a2ce0bfc5a0e7336899fee870a7))
- start the SDK's live writing from the page's latest version ([#66](https://github.com/busypeopleapp/server/issues/66)) ([8798520](https://github.com/busypeopleapp/server/commit/8798520f15646dd825b67f5fa45500f866f24fe9))
- open the SDK's WebSockets on servers that speak HTTP/2 ([#75](https://github.com/busypeopleapp/server/issues/75)) ([5aa1aaf](https://github.com/busypeopleapp/server/commit/5aa1aafc824d5e579fef64517aeadf8c32a1d3bd))

#### translations
- start the SDK's live writing from the page's latest version ([#66](https://github.com/busypeopleapp/server/issues/66)) ([8798520](https://github.com/busypeopleapp/server/commit/8798520f15646dd825b67f5fa45500f866f24fe9))

### Test

#### documentation
- fix a flaky metric check and the lint of the pre-commit hook ([#61](https://github.com/busypeopleapp/server/issues/61)) ([2028884](https://github.com/busypeopleapp/server/commit/202888485975ad3dcfae49cd2952db0bdb486adc))

#### tooling
- fix a flaky metric check and the lint of the pre-commit hook ([#61](https://github.com/busypeopleapp/server/issues/61)) ([2028884](https://github.com/busypeopleapp/server/commit/202888485975ad3dcfae49cd2952db0bdb486adc))

<a name="v1.14.0"></a>

## [v1.14.0] - 2026-12-26

### Docs

#### documentation
- changelog of v1.14.0 ([e37b096](https://github.com/busypeopleapp/server/commit/e37b096f108cdedea3681c8b5463a1e33a7a6729))

### Feat

#### documentation
- list the third-party licences on GET /licences ([#56](https://github.com/busypeopleapp/server/issues/56)) ([1b50c78](https://github.com/busypeopleapp/server/commit/1b50c7804a43d40e4b1fef00f9eca0605bb0758a))
- publish the images for arm64 too ([#60](https://github.com/busypeopleapp/server/issues/60)) ([27358c8](https://github.com/busypeopleapp/server/commit/27358c8fce5953d8e6e6ff23cb7b55293bff6e1a))
- run the web app in the Docker Compose example ([#59](https://github.com/busypeopleapp/server/issues/59)) ([96d8e39](https://github.com/busypeopleapp/server/commit/96d8e391176d988cf1ee7ec0a4b3111bbc9a9c34))

#### foundation
- list the third-party licences on GET /licences ([#56](https://github.com/busypeopleapp/server/issues/56)) ([1b50c78](https://github.com/busypeopleapp/server/commit/1b50c7804a43d40e4b1fef00f9eca0605bb0758a))

#### tooling
- list the third-party licences on GET /licences ([#56](https://github.com/busypeopleapp/server/issues/56)) ([1b50c78](https://github.com/busypeopleapp/server/commit/1b50c7804a43d40e4b1fef00f9eca0605bb0758a))
- publish the images for arm64 too ([#60](https://github.com/busypeopleapp/server/issues/60)) ([27358c8](https://github.com/busypeopleapp/server/commit/27358c8fce5953d8e6e6ff23cb7b55293bff6e1a))
- run the web app in the Docker Compose example ([#59](https://github.com/busypeopleapp/server/issues/59)) ([96d8e39](https://github.com/busypeopleapp/server/commit/96d8e391176d988cf1ee7ec0a4b3111bbc9a9c34))

#### translations
- list the third-party licences on GET /licences ([#56](https://github.com/busypeopleapp/server/issues/56)) ([1b50c78](https://github.com/busypeopleapp/server/commit/1b50c7804a43d40e4b1fef00f9eca0605bb0758a))

### Fix

#### documentation
- leave the messages of init to the server ([#58](https://github.com/busypeopleapp/server/issues/58)) ([5adc0f3](https://github.com/busypeopleapp/server/commit/5adc0f361034506a4d52cd53455f9097ce35095f))
- tell when invitations expire in the inviter's time zone ([#55](https://github.com/busypeopleapp/server/issues/55)) ([6f214fa](https://github.com/busypeopleapp/server/commit/6f214fa2872dd890fccb0379f138dd666890c1a4))
- carry the third-party licence texts in the container images ([#57](https://github.com/busypeopleapp/server/issues/57)) ([7a998b7](https://github.com/busypeopleapp/server/commit/7a998b77678cf9dc83fae1d8c000e8c602ebaad8))

#### foundation
- leave the messages of init to the server ([#58](https://github.com/busypeopleapp/server/issues/58)) ([5adc0f3](https://github.com/busypeopleapp/server/commit/5adc0f361034506a4d52cd53455f9097ce35095f))
- tell when invitations expire in the inviter's time zone ([#55](https://github.com/busypeopleapp/server/issues/55)) ([6f214fa](https://github.com/busypeopleapp/server/commit/6f214fa2872dd890fccb0379f138dd666890c1a4))

#### tooling
- carry the third-party licence texts in the container images ([#57](https://github.com/busypeopleapp/server/issues/57)) ([7a998b7](https://github.com/busypeopleapp/server/commit/7a998b77678cf9dc83fae1d8c000e8c602ebaad8))

#### translations
- carry the third-party licence texts in the container images ([#57](https://github.com/busypeopleapp/server/issues/57)) ([7a998b7](https://github.com/busypeopleapp/server/commit/7a998b77678cf9dc83fae1d8c000e8c602ebaad8))

<a name="v1.13.0"></a>

## [v1.13.0] - 2026-12-25

### Ci
- expect the new start error when checking the images ([#54](https://github.com/busypeopleapp/server/issues/54)) ([d78c7c8](https://github.com/busypeopleapp/server/commit/d78c7c85ac8191aa154562445dd287119ac25229))

### Docs

#### documentation
- changelog of v1.13.0 ([5425b27](https://github.com/busypeopleapp/server/commit/5425b277b9deeb4f697697e1039761542e28031c))

### Feat

#### documentation
- link every mail to its documentation page ([#52](https://github.com/busypeopleapp/server/issues/52)) ([dfb10ec](https://github.com/busypeopleapp/server/commit/dfb10ec3a1d474d32cf8b169af3d5743512765a9))

#### foundation
- link every mail to its documentation page ([#52](https://github.com/busypeopleapp/server/issues/52)) ([dfb10ec](https://github.com/busypeopleapp/server/commit/dfb10ec3a1d474d32cf8b169af3d5743512765a9))

#### tooling
- link every mail to its documentation page ([#52](https://github.com/busypeopleapp/server/issues/52)) ([dfb10ec](https://github.com/busypeopleapp/server/commit/dfb10ec3a1d474d32cf8b169af3d5743512765a9))

#### translations
- link every mail to its documentation page ([#52](https://github.com/busypeopleapp/server/issues/52)) ([dfb10ec](https://github.com/busypeopleapp/server/commit/dfb10ec3a1d474d32cf8b169af3d5743512765a9))

### Fix

#### documentation
- start and stop the servers cleanly ([#53](https://github.com/busypeopleapp/server/issues/53)) ([665f19a](https://github.com/busypeopleapp/server/commit/665f19a606b5041e14f0bb5ec94027fc1a56296c))

#### foundation
- start and stop the servers cleanly ([#53](https://github.com/busypeopleapp/server/issues/53)) ([665f19a](https://github.com/busypeopleapp/server/commit/665f19a606b5041e14f0bb5ec94027fc1a56296c))

<a name="v1.12.0"></a>

## [v1.12.0] - 2026-12-25

### Docs

#### documentation
- changelog of v1.12.0 ([1302443](https://github.com/busypeopleapp/server/commit/1302443a99ea637040b6d7afac9101972beb866a))

### Feat

#### database
- control channel between the API and the SFU and TURN servers ([#46](https://github.com/busypeopleapp/server/issues/46)) ([66ec89b](https://github.com/busypeopleapp/server/commit/66ec89bcc831bd73117d9c3c0f24dc8314f4a425))
- calls on the least loaded SFU, TURN servers chosen for each device, and end of the calls of lost SFUs ([#49](https://github.com/busypeopleapp/server/issues/49)) ([a80b07a](https://github.com/busypeopleapp/server/commit/a80b07aedff7a7d4c390e5e11f2fe148785eb3b6))
- SFU on its control channel, without database, cache or broker ([#47](https://github.com/busypeopleapp/server/issues/47)) ([42260d6](https://github.com/busypeopleapp/server/commit/42260d653dc284865e5dec3b1d0c0f8aed7b955a))
- registry of the SFU and TURN servers, and keys of the calls ([#45](https://github.com/busypeopleapp/server/issues/45)) ([a6f94a9](https://github.com/busypeopleapp/server/commit/a6f94a95dc28f5c54f73268f2f88ae7cf9c0eb00))

#### documentation
- control channel between the API and the SFU and TURN servers ([#46](https://github.com/busypeopleapp/server/issues/46)) ([66ec89b](https://github.com/busypeopleapp/server/commit/66ec89bcc831bd73117d9c3c0f24dc8314f4a425))
- calls on the least loaded SFU, TURN servers chosen for each device, and end of the calls of lost SFUs ([#49](https://github.com/busypeopleapp/server/issues/49)) ([a80b07a](https://github.com/busypeopleapp/server/commit/a80b07aedff7a7d4c390e5e11f2fe148785eb3b6))
- SFU on its control channel, without database, cache or broker ([#47](https://github.com/busypeopleapp/server/issues/47)) ([42260d6](https://github.com/busypeopleapp/server/commit/42260d653dc284865e5dec3b1d0c0f8aed7b955a))
- registry of the SFU and TURN servers, and keys of the calls ([#45](https://github.com/busypeopleapp/server/issues/45)) ([a6f94a9](https://github.com/busypeopleapp/server/commit/a6f94a95dc28f5c54f73268f2f88ae7cf9c0eb00))
- TURN server on its control channel, without database, cache or broker ([#48](https://github.com/busypeopleapp/server/issues/48)) ([20567ea](https://github.com/busypeopleapp/server/commit/20567ead090d606d39a5092301967b4377791f1b))

#### foundation
- control channel between the API and the SFU and TURN servers ([#46](https://github.com/busypeopleapp/server/issues/46)) ([66ec89b](https://github.com/busypeopleapp/server/commit/66ec89bcc831bd73117d9c3c0f24dc8314f4a425))
- calls on the least loaded SFU, TURN servers chosen for each device, and end of the calls of lost SFUs ([#49](https://github.com/busypeopleapp/server/issues/49)) ([a80b07a](https://github.com/busypeopleapp/server/commit/a80b07aedff7a7d4c390e5e11f2fe148785eb3b6))
- SFU on its control channel, without database, cache or broker ([#47](https://github.com/busypeopleapp/server/issues/47)) ([42260d6](https://github.com/busypeopleapp/server/commit/42260d653dc284865e5dec3b1d0c0f8aed7b955a))
- registry of the SFU and TURN servers, and keys of the calls ([#45](https://github.com/busypeopleapp/server/issues/45)) ([a6f94a9](https://github.com/busypeopleapp/server/commit/a6f94a95dc28f5c54f73268f2f88ae7cf9c0eb00))
- TURN server on its control channel, without database, cache or broker ([#48](https://github.com/busypeopleapp/server/issues/48)) ([20567ea](https://github.com/busypeopleapp/server/commit/20567ead090d606d39a5092301967b4377791f1b))
- ask no STUN server when the SFU knows its address ([#51](https://github.com/busypeopleapp/server/issues/51)) ([e0e1fd8](https://github.com/busypeopleapp/server/commit/e0e1fd884d6adb52fe741a090edc5dcc54cc313f))
- limit the addresses the SFU uses for media ([#50](https://github.com/busypeopleapp/server/issues/50)) ([44b6ea1](https://github.com/busypeopleapp/server/commit/44b6ea1da6ead90ca8eefc3cb411762d347d5958))

#### translations
- calls on the least loaded SFU, TURN servers chosen for each device, and end of the calls of lost SFUs ([#49](https://github.com/busypeopleapp/server/issues/49)) ([a80b07a](https://github.com/busypeopleapp/server/commit/a80b07aedff7a7d4c390e5e11f2fe148785eb3b6))
- SFU on its control channel, without database, cache or broker ([#47](https://github.com/busypeopleapp/server/issues/47)) ([42260d6](https://github.com/busypeopleapp/server/commit/42260d653dc284865e5dec3b1d0c0f8aed7b955a))
- registry of the SFU and TURN servers, and keys of the calls ([#45](https://github.com/busypeopleapp/server/issues/45)) ([a6f94a9](https://github.com/busypeopleapp/server/commit/a6f94a95dc28f5c54f73268f2f88ae7cf9c0eb00))
- TURN server on its control channel, without database, cache or broker ([#48](https://github.com/busypeopleapp/server/issues/48)) ([20567ea](https://github.com/busypeopleapp/server/commit/20567ead090d606d39a5092301967b4377791f1b))

<a name="v1.11.0"></a>

## [v1.11.0] - 2026-12-24

### Ci

#### tooling
- run the release bot's workflows in their own environment ([#42](https://github.com/busypeopleapp/server/issues/42)) ([1979027](https://github.com/busypeopleapp/server/commit/19790279afd70a772e2c2e379d1b8542d2232aa9))

### Docs

#### documentation
- changelog of v1.11.0 ([acf0698](https://github.com/busypeopleapp/server/commit/acf0698f386be8f499688f918d4417e964e46ea9))

### Feat

#### database
- let instance admins set a workspace's default language ([#43](https://github.com/busypeopleapp/server/issues/43)) ([05dc692](https://github.com/busypeopleapp/server/commit/05dc6929f2348e9bd12bae442f39fe9a0ec8886a))

#### documentation
- let instance admins set a workspace's default language ([#43](https://github.com/busypeopleapp/server/issues/43)) ([05dc692](https://github.com/busypeopleapp/server/commit/05dc6929f2348e9bd12bae442f39fe9a0ec8886a))
- MCP tools to set, list and change reminders, and to delete an event ([#44](https://github.com/busypeopleapp/server/issues/44)) ([974d422](https://github.com/busypeopleapp/server/commit/974d42228bc27ee0473c37fe99de57a17b97d1b9))

#### foundation
- let instance admins set a workspace's default language ([#43](https://github.com/busypeopleapp/server/issues/43)) ([05dc692](https://github.com/busypeopleapp/server/commit/05dc6929f2348e9bd12bae442f39fe9a0ec8886a))
- MCP tools to set, list and change reminders, and to delete an event ([#44](https://github.com/busypeopleapp/server/issues/44)) ([974d422](https://github.com/busypeopleapp/server/commit/974d42228bc27ee0473c37fe99de57a17b97d1b9))

#### translations
- let instance admins set a workspace's default language ([#43](https://github.com/busypeopleapp/server/issues/43)) ([05dc692](https://github.com/busypeopleapp/server/commit/05dc6929f2348e9bd12bae442f39fe9a0ec8886a))

<a name="v1.10.1"></a>

## [v1.10.1] - 2026-12-24

### Docs

#### documentation
- changelog of v1.10.1 ([967dafe](https://github.com/busypeopleapp/server/commit/967dafe7011e6bcd10767c83ae38c45ed32634ed))

### Fix

#### documentation
- let the MCP tools' answers gain fields without breaking connected clients ([#41](https://github.com/busypeopleapp/server/issues/41)) ([64dc966](https://github.com/busypeopleapp/server/commit/64dc966b10005b42680c72b2879c6850191c94c1))

#### foundation
- let the MCP tools' answers gain fields without breaking connected clients ([#41](https://github.com/busypeopleapp/server/issues/41)) ([64dc966](https://github.com/busypeopleapp/server/commit/64dc966b10005b42680c72b2879c6850191c94c1))

<a name="v1.10.0"></a>

## [v1.10.0] - 2026-12-24

### Ci
- make a release's images from those already tried ([#21](https://github.com/busypeopleapp/server/issues/21)) ([61673fe](https://github.com/busypeopleapp/server/commit/61673fe910882e493706d5cf6624d085df85c294))
- build the images of a commit of next on demand ([#19](https://github.com/busypeopleapp/server/issues/19)) ([14631a8](https://github.com/busypeopleapp/server/commit/14631a86f77d832d703a0fc6bf191e9a5bcff104))

#### documentation
- delete the old images of next each week ([#22](https://github.com/busypeopleapp/server/issues/22)) ([dd94ba3](https://github.com/busypeopleapp/server/commit/dd94ba3e99e3c1fdf78bd5d8e56e6f79bff3e612))
- accept only published versions of our other repositories ([#20](https://github.com/busypeopleapp/server/issues/20)) ([8f1333c](https://github.com/busypeopleapp/server/commit/8f1333cc0f6f075941180988318581c0aecf625e))
- gather the next release on the next branch, main holds released code only ([#18](https://github.com/busypeopleapp/server/issues/18)) ([f704afc](https://github.com/busypeopleapp/server/commit/f704afcad54515136714190d308bea5990f9a1bb))

#### tooling
- accept only published versions of our other repositories ([#20](https://github.com/busypeopleapp/server/issues/20)) ([8f1333c](https://github.com/busypeopleapp/server/commit/8f1333cc0f6f075941180988318581c0aecf625e))
- gather the next release on the next branch, main holds released code only ([#18](https://github.com/busypeopleapp/server/issues/18)) ([f704afc](https://github.com/busypeopleapp/server/commit/f704afcad54515136714190d308bea5990f9a1bb))

### Docs

#### documentation
- changelog of v1.10.0 ([70fcb6f](https://github.com/busypeopleapp/server/commit/70fcb6f34c0840f8657793ad8cba233ceaa4085c))

### Feat

#### database
- let a workspace have no storage, empty its description and list its current members ([#36](https://github.com/busypeopleapp/server/issues/36)) ([4d69980](https://github.com/busypeopleapp/server/commit/4d69980897d2ae62c57f92060ba04c2149c21c4d))
- let statuses complete their tasks ([#35](https://github.com/busypeopleapp/server/issues/35)) ([8b40894](https://github.com/busypeopleapp/server/commit/8b408943ccd59e0a82a972214350678c058e5ad9))
- notify a member when a task is assigned to them ([#27](https://github.com/busypeopleapp/server/issues/27)) ([a4b017c](https://github.com/busypeopleapp/server/commit/a4b017c4e02bb7d9e231af2937d792c60c9f3cd8))
- replay the live changes missed since a cursor ([#25](https://github.com/busypeopleapp/server/issues/25)) ([6f19a17](https://github.com/busypeopleapp/server/commit/6f19a17f3bfdcc2f84a6220fb8e99ebb3fb8eb54))
- store the live changes clients will catch up on ([#24](https://github.com/busypeopleapp/server/issues/24)) ([7dbabb1](https://github.com/busypeopleapp/server/commit/7dbabb17dbbed01165ebb842918045c95cf92aee))

#### documentation
- let a workspace have no storage, empty its description and list its current members ([#36](https://github.com/busypeopleapp/server/issues/36)) ([4d69980](https://github.com/busypeopleapp/server/commit/4d69980897d2ae62c57f92060ba04c2149c21c4d))
- let statuses complete their tasks ([#35](https://github.com/busypeopleapp/server/issues/35)) ([8b40894](https://github.com/busypeopleapp/server/commit/8b408943ccd59e0a82a972214350678c058e5ad9))
- notify a member when a task is assigned to them ([#27](https://github.com/busypeopleapp/server/issues/27)) ([a4b017c](https://github.com/busypeopleapp/server/commit/a4b017c4e02bb7d9e231af2937d792c60c9f3cd8))
- replay the live changes missed since a cursor ([#25](https://github.com/busypeopleapp/server/issues/25)) ([6f19a17](https://github.com/busypeopleapp/server/commit/6f19a17f3bfdcc2f84a6220fb8e99ebb3fb8eb54))
- store the live changes clients will catch up on ([#24](https://github.com/busypeopleapp/server/issues/24)) ([7dbabb1](https://github.com/busypeopleapp/server/commit/7dbabb17dbbed01165ebb842918045c95cf92aee))
- refuse instance admins locking themselves out, and give the names in the instance a route ([#37](https://github.com/busypeopleapp/server/issues/37)) ([1c26be6](https://github.com/busypeopleapp/server/commit/1c26be6455a5b8a7eb1c7b697c586b6b85c67613))
- create a user in workspaces and invite them in one call ([#34](https://github.com/busypeopleapp/server/issues/34)) ([8085385](https://github.com/busypeopleapp/server/commit/8085385c725b07f468432e26bff9345c962407e6))
- name the default task statuses in the creator's language ([#28](https://github.com/busypeopleapp/server/issues/28)) ([537532f](https://github.com/busypeopleapp/server/commit/537532f88e9ee7af0f937a0953eed857b31220d2))
- tell a member's devices which notifications they read ([#26](https://github.com/busypeopleapp/server/issues/26)) ([e825c11](https://github.com/busypeopleapp/server/commit/e825c1181f45e6c0542e4e0de1185aada198a4ed))

#### foundation
- let a workspace have no storage, empty its description and list its current members ([#36](https://github.com/busypeopleapp/server/issues/36)) ([4d69980](https://github.com/busypeopleapp/server/commit/4d69980897d2ae62c57f92060ba04c2149c21c4d))
- let statuses complete their tasks ([#35](https://github.com/busypeopleapp/server/issues/35)) ([8b40894](https://github.com/busypeopleapp/server/commit/8b408943ccd59e0a82a972214350678c058e5ad9))
- notify a member when a task is assigned to them ([#27](https://github.com/busypeopleapp/server/issues/27)) ([a4b017c](https://github.com/busypeopleapp/server/commit/a4b017c4e02bb7d9e231af2937d792c60c9f3cd8))
- replay the live changes missed since a cursor ([#25](https://github.com/busypeopleapp/server/issues/25)) ([6f19a17](https://github.com/busypeopleapp/server/commit/6f19a17f3bfdcc2f84a6220fb8e99ebb3fb8eb54))
- store the live changes clients will catch up on ([#24](https://github.com/busypeopleapp/server/issues/24)) ([7dbabb1](https://github.com/busypeopleapp/server/commit/7dbabb17dbbed01165ebb842918045c95cf92aee))
- refuse instance admins locking themselves out, and give the names in the instance a route ([#37](https://github.com/busypeopleapp/server/issues/37)) ([1c26be6](https://github.com/busypeopleapp/server/commit/1c26be6455a5b8a7eb1c7b697c586b6b85c67613))
- create a user in workspaces and invite them in one call ([#34](https://github.com/busypeopleapp/server/issues/34)) ([8085385](https://github.com/busypeopleapp/server/commit/8085385c725b07f468432e26bff9345c962407e6))
- name the default task statuses in the creator's language ([#28](https://github.com/busypeopleapp/server/issues/28)) ([537532f](https://github.com/busypeopleapp/server/commit/537532f88e9ee7af0f937a0953eed857b31220d2))
- tell a member's devices which notifications they read ([#26](https://github.com/busypeopleapp/server/issues/26)) ([e825c11](https://github.com/busypeopleapp/server/commit/e825c1181f45e6c0542e4e0de1185aada198a4ed))

#### translations
- let a workspace have no storage, empty its description and list its current members ([#36](https://github.com/busypeopleapp/server/issues/36)) ([4d69980](https://github.com/busypeopleapp/server/commit/4d69980897d2ae62c57f92060ba04c2149c21c4d))
- let statuses complete their tasks ([#35](https://github.com/busypeopleapp/server/issues/35)) ([8b40894](https://github.com/busypeopleapp/server/commit/8b408943ccd59e0a82a972214350678c058e5ad9))
- notify a member when a task is assigned to them ([#27](https://github.com/busypeopleapp/server/issues/27)) ([a4b017c](https://github.com/busypeopleapp/server/commit/a4b017c4e02bb7d9e231af2937d792c60c9f3cd8))
- replay the live changes missed since a cursor ([#25](https://github.com/busypeopleapp/server/issues/25)) ([6f19a17](https://github.com/busypeopleapp/server/commit/6f19a17f3bfdcc2f84a6220fb8e99ebb3fb8eb54))
- store the live changes clients will catch up on ([#24](https://github.com/busypeopleapp/server/issues/24)) ([7dbabb1](https://github.com/busypeopleapp/server/commit/7dbabb17dbbed01165ebb842918045c95cf92aee))
- refuse instance admins locking themselves out, and give the names in the instance a route ([#37](https://github.com/busypeopleapp/server/issues/37)) ([1c26be6](https://github.com/busypeopleapp/server/commit/1c26be6455a5b8a7eb1c7b697c586b6b85c67613))
- create a user in workspaces and invite them in one call ([#34](https://github.com/busypeopleapp/server/issues/34)) ([8085385](https://github.com/busypeopleapp/server/commit/8085385c725b07f468432e26bff9345c962407e6))
- name the default task statuses in the creator's language ([#28](https://github.com/busypeopleapp/server/issues/28)) ([537532f](https://github.com/busypeopleapp/server/commit/537532f88e9ee7af0f937a0953eed857b31220d2))
- tell a member's devices which notifications they read ([#26](https://github.com/busypeopleapp/server/issues/26)) ([e825c11](https://github.com/busypeopleapp/server/commit/e825c1181f45e6c0542e4e0de1185aada198a4ed))

### Fix

#### database
- show the workspace activity again after a member is erased ([#39](https://github.com/busypeopleapp/server/issues/39)) ([a49f78a](https://github.com/busypeopleapp/server/commit/a49f78a1e655b379a4c41336e37298e0b1a2d1b4))
- ignore accents in page search ([#29](https://github.com/busypeopleapp/server/issues/29)) ([c18578a](https://github.com/busypeopleapp/server/commit/c18578a0ffd75b358b485c14f698e888a09772cb))
- list the tasks without a status along with those of other statuses ([#40](https://github.com/busypeopleapp/server/issues/40)) ([55689df](https://github.com/busypeopleapp/server/commit/55689df8b6588ff5235c2897269fb1c46fc6fa1f))
- delete a plan that workspaces use ([#32](https://github.com/busypeopleapp/server/issues/32)) ([c73984f](https://github.com/busypeopleapp/server/commit/c73984f7ff53533017e7014fedcf5c030438b441))

#### documentation
- show the workspace activity again after a member is erased ([#39](https://github.com/busypeopleapp/server/issues/39)) ([a49f78a](https://github.com/busypeopleapp/server/commit/a49f78a1e655b379a4c41336e37298e0b1a2d1b4))
- ignore accents in page search ([#29](https://github.com/busypeopleapp/server/issues/29)) ([c18578a](https://github.com/busypeopleapp/server/commit/c18578a0ffd75b358b485c14f698e888a09772cb))
- list the tasks without a status along with those of other statuses ([#40](https://github.com/busypeopleapp/server/issues/40)) ([55689df](https://github.com/busypeopleapp/server/commit/55689df8b6588ff5235c2897269fb1c46fc6fa1f))
- delete a plan that workspaces use ([#32](https://github.com/busypeopleapp/server/issues/32)) ([c73984f](https://github.com/busypeopleapp/server/commit/c73984f7ff53533017e7014fedcf5c030438b441))
- report integrations as unavailable while the instance has them off ([#30](https://github.com/busypeopleapp/server/issues/30)) ([d3c1418](https://github.com/busypeopleapp/server/commit/d3c14187ed9170b95b0436433ff858e7bf56d29b))
- answer 200 to GET /sessions/refresh, as its spec says ([#23](https://github.com/busypeopleapp/server/issues/23)) ([9b0ad20](https://github.com/busypeopleapp/server/commit/9b0ad20f443a96a90435ccf1f25bb3b6dd0e50c0))
- tell when an invitation can be sent again, and until when links work, with the time zone ([#38](https://github.com/busypeopleapp/server/issues/38)) ([47af6e8](https://github.com/busypeopleapp/server/commit/47af6e86386b8dc1567457e07fcdebcf205dbed6))
- tell why a storage cannot be deleted, and answer 201 to a created workspace ([#33](https://github.com/busypeopleapp/server/issues/33)) ([df46970](https://github.com/busypeopleapp/server/commit/df46970f078cd84c9ee60b534ae2b7473e849d10))
- make the legal text of emails an instance setting ([#31](https://github.com/busypeopleapp/server/issues/31)) ([33eee5d](https://github.com/busypeopleapp/server/commit/33eee5d3dfbd748ee4c02968e7200d61487d1d2a))

#### foundation
- show the workspace activity again after a member is erased ([#39](https://github.com/busypeopleapp/server/issues/39)) ([a49f78a](https://github.com/busypeopleapp/server/commit/a49f78a1e655b379a4c41336e37298e0b1a2d1b4))
- ignore accents in page search ([#29](https://github.com/busypeopleapp/server/issues/29)) ([c18578a](https://github.com/busypeopleapp/server/commit/c18578a0ffd75b358b485c14f698e888a09772cb))
- list the tasks without a status along with those of other statuses ([#40](https://github.com/busypeopleapp/server/issues/40)) ([55689df](https://github.com/busypeopleapp/server/commit/55689df8b6588ff5235c2897269fb1c46fc6fa1f))
- delete a plan that workspaces use ([#32](https://github.com/busypeopleapp/server/issues/32)) ([c73984f](https://github.com/busypeopleapp/server/commit/c73984f7ff53533017e7014fedcf5c030438b441))
- report integrations as unavailable while the instance has them off ([#30](https://github.com/busypeopleapp/server/issues/30)) ([d3c1418](https://github.com/busypeopleapp/server/commit/d3c14187ed9170b95b0436433ff858e7bf56d29b))
- answer 200 to GET /sessions/refresh, as its spec says ([#23](https://github.com/busypeopleapp/server/issues/23)) ([9b0ad20](https://github.com/busypeopleapp/server/commit/9b0ad20f443a96a90435ccf1f25bb3b6dd0e50c0))
- tell when an invitation can be sent again, and until when links work, with the time zone ([#38](https://github.com/busypeopleapp/server/issues/38)) ([47af6e8](https://github.com/busypeopleapp/server/commit/47af6e86386b8dc1567457e07fcdebcf205dbed6))
- tell why a storage cannot be deleted, and answer 201 to a created workspace ([#33](https://github.com/busypeopleapp/server/issues/33)) ([df46970](https://github.com/busypeopleapp/server/commit/df46970f078cd84c9ee60b534ae2b7473e849d10))
- make the legal text of emails an instance setting ([#31](https://github.com/busypeopleapp/server/issues/31)) ([33eee5d](https://github.com/busypeopleapp/server/commit/33eee5d3dfbd748ee4c02968e7200d61487d1d2a))

#### translations
- list the tasks without a status along with those of other statuses ([#40](https://github.com/busypeopleapp/server/issues/40)) ([55689df](https://github.com/busypeopleapp/server/commit/55689df8b6588ff5235c2897269fb1c46fc6fa1f))
- delete a plan that workspaces use ([#32](https://github.com/busypeopleapp/server/issues/32)) ([c73984f](https://github.com/busypeopleapp/server/commit/c73984f7ff53533017e7014fedcf5c030438b441))
- tell when an invitation can be sent again, and until when links work, with the time zone ([#38](https://github.com/busypeopleapp/server/issues/38)) ([47af6e8](https://github.com/busypeopleapp/server/commit/47af6e86386b8dc1567457e07fcdebcf205dbed6))
- tell why a storage cannot be deleted, and answer 201 to a created workspace ([#33](https://github.com/busypeopleapp/server/issues/33)) ([df46970](https://github.com/busypeopleapp/server/commit/df46970f078cd84c9ee60b534ae2b7473e849d10))
- make the legal text of emails an instance setting ([#31](https://github.com/busypeopleapp/server/issues/31)) ([33eee5d](https://github.com/busypeopleapp/server/commit/33eee5d3dfbd748ee4c02968e7200d61487d1d2a))

<a name="v1.9.0"></a>

## [v1.9.0] - 2026-12-21

### Docs

#### documentation
- changelog of v1.9.0 ([7afcde8](https://github.com/busypeopleapp/server/commit/7afcde89cd905e4136d85ba2abc46695903e9a3c))

### Feat

#### database
- document versions keep who saved them ([#17](https://github.com/busypeopleapp/server/issues/17)) ([34ac84f](https://github.com/busypeopleapp/server/commit/34ac84fa07e68452af9427b89942d1711f380daa))

#### documentation
- document versions keep who saved them ([#17](https://github.com/busypeopleapp/server/issues/17)) ([34ac84f](https://github.com/busypeopleapp/server/commit/34ac84fa07e68452af9427b89942d1711f380daa))

#### foundation
- document versions keep who saved them ([#17](https://github.com/busypeopleapp/server/issues/17)) ([34ac84f](https://github.com/busypeopleapp/server/commit/34ac84fa07e68452af9427b89942d1711f380daa))

<a name="v1.8.0"></a>

## [v1.8.0] - 2026-12-21

### Docs

#### documentation
- changelog of v1.8.0 ([089f9ab](https://github.com/busypeopleapp/server/commit/089f9ab5674f00f8fd5c1c1ebbdb3c6dc216d7cb))

### Feat

#### database
- sessions keep the name of the device an app runs on ([#16](https://github.com/busypeopleapp/server/issues/16)) ([d3fb3f8](https://github.com/busypeopleapp/server/commit/d3fb3f8a4ce5dc26a768f14c9d63166e39b91d93))

#### documentation
- sessions keep the name of the device an app runs on ([#16](https://github.com/busypeopleapp/server/issues/16)) ([d3fb3f8](https://github.com/busypeopleapp/server/commit/d3fb3f8a4ce5dc26a768f14c9d63166e39b91d93))

#### foundation
- sessions keep the name of the device an app runs on ([#16](https://github.com/busypeopleapp/server/issues/16)) ([d3fb3f8](https://github.com/busypeopleapp/server/commit/d3fb3f8a4ce5dc26a768f14c9d63166e39b91d93))

#### translations
- sessions keep the name of the device an app runs on ([#16](https://github.com/busypeopleapp/server/issues/16)) ([d3fb3f8](https://github.com/busypeopleapp/server/commit/d3fb3f8a4ce5dc26a768f14c9d63166e39b91d93))

<a name="v1.7.0"></a>

## [v1.7.0] - 2026-12-21

### Docs

#### documentation
- changelog of v1.7.0 ([af42a02](https://github.com/busypeopleapp/server/commit/af42a022e5df3c2a2b102f31cbfd0331620a634e))

### Feat

#### documentation
- thread lists return comments in Markdown on demand, and instances can refuse apps older than a minimum version ([#15](https://github.com/busypeopleapp/server/issues/15)) ([40d9115](https://github.com/busypeopleapp/server/commit/40d9115b9953725e5e54c0fa299d1bead2383c1f))

#### foundation
- thread lists return comments in Markdown on demand, and instances can refuse apps older than a minimum version ([#15](https://github.com/busypeopleapp/server/issues/15)) ([40d9115](https://github.com/busypeopleapp/server/commit/40d9115b9953725e5e54c0fa299d1bead2383c1f))

#### translations
- thread lists return comments in Markdown on demand, and instances can refuse apps older than a minimum version ([#15](https://github.com/busypeopleapp/server/issues/15)) ([40d9115](https://github.com/busypeopleapp/server/commit/40d9115b9953725e5e54c0fa299d1bead2383c1f))

<a name="v1.6.0"></a>

## [v1.6.0] - 2026-12-21

### Docs

#### documentation
- changelog of v1.6.0 ([2f17751](https://github.com/busypeopleapp/server/commit/2f17751b350766a94c49b6032702cb774fd61823))

### Feat

#### database
- apps can confirm identity through the browser from this release, and app sessions no longer count as freshly confirmed ([#14](https://github.com/busypeopleapp/server/issues/14)) ([8f9ce3a](https://github.com/busypeopleapp/server/commit/8f9ce3a24fc3cf0187e9f7dd409333b5d96f1398))

#### documentation
- apps can confirm identity through the browser from this release, and app sessions no longer count as freshly confirmed ([#14](https://github.com/busypeopleapp/server/issues/14)) ([8f9ce3a](https://github.com/busypeopleapp/server/commit/8f9ce3a24fc3cf0187e9f7dd409333b5d96f1398))

#### foundation
- apps can confirm identity through the browser from this release, and app sessions no longer count as freshly confirmed ([#14](https://github.com/busypeopleapp/server/issues/14)) ([8f9ce3a](https://github.com/busypeopleapp/server/commit/8f9ce3a24fc3cf0187e9f7dd409333b5d96f1398))

#### translations
- apps can confirm identity through the browser from this release, and app sessions no longer count as freshly confirmed ([#14](https://github.com/busypeopleapp/server/issues/14)) ([8f9ce3a](https://github.com/busypeopleapp/server/commit/8f9ce3a24fc3cf0187e9f7dd409333b5d96f1398))

<a name="v1.5.0"></a>

## [v1.5.0] - 2026-12-20

### Docs

#### documentation
- changelog of v1.5.0 ([ede5059](https://github.com/busypeopleapp/server/commit/ede5059a160776bdfdc75a301c2a178d3472fed7))

### Feat

#### documentation
- ship the OpenAPI document with every pkg/api release ([#13](https://github.com/busypeopleapp/server/issues/13)) ([a89ec64](https://github.com/busypeopleapp/server/commit/a89ec64dfb213542a58de8ef0022026a2e7d0645))

#### foundation
- ship the OpenAPI document with every pkg/api release ([#13](https://github.com/busypeopleapp/server/issues/13)) ([a89ec64](https://github.com/busypeopleapp/server/commit/a89ec64dfb213542a58de8ef0022026a2e7d0645))

#### tooling
- ship the OpenAPI document with every pkg/api release ([#13](https://github.com/busypeopleapp/server/issues/13)) ([a89ec64](https://github.com/busypeopleapp/server/commit/a89ec64dfb213542a58de8ef0022026a2e7d0645))

<a name="v1.4.0"></a>

## [v1.4.0] - 2026-12-20

### Docs

#### documentation
- changelog of v1.4.0 ([2fe692e](https://github.com/busypeopleapp/server/commit/2fe692e32ac531de5f04dea09bd59dfa86ac7b01))

### Feat

#### documentation
- a user idle on every device reads as away ([#12](https://github.com/busypeopleapp/server/issues/12)) ([2381c6b](https://github.com/busypeopleapp/server/commit/2381c6b430f06826aec74a000810cb283a0af94c))

#### foundation
- a user idle on every device reads as away ([#12](https://github.com/busypeopleapp/server/issues/12)) ([2381c6b](https://github.com/busypeopleapp/server/commit/2381c6b430f06826aec74a000810cb283a0af94c))

#### translations
- a user idle on every device reads as away ([#12](https://github.com/busypeopleapp/server/issues/12)) ([2381c6b](https://github.com/busypeopleapp/server/commit/2381c6b430f06826aec74a000810cb283a0af94c))

<a name="v1.3.0"></a>

## [v1.3.0] - 2026-12-20

### Docs

#### documentation
- changelog of v1.3.0 ([1de09d6](https://github.com/busypeopleapp/server/commit/1de09d6144d744c9b54a0cad3b8a4a72f6ab8fc2))

### Feat

#### documentation
- prepare the server for the command line app ([#11](https://github.com/busypeopleapp/server/issues/11)) ([26c14c3](https://github.com/busypeopleapp/server/commit/26c14c3922baab07600a2e7da4efb1bf0279413d))

#### foundation
- prepare the server for the command line app ([#11](https://github.com/busypeopleapp/server/issues/11)) ([26c14c3](https://github.com/busypeopleapp/server/commit/26c14c3922baab07600a2e7da4efb1bf0279413d))

#### tooling
- prepare the server for the command line app ([#11](https://github.com/busypeopleapp/server/issues/11)) ([26c14c3](https://github.com/busypeopleapp/server/commit/26c14c3922baab07600a2e7da4efb1bf0279413d))

#### translations
- prepare the server for the command line app ([#11](https://github.com/busypeopleapp/server/issues/11)) ([26c14c3](https://github.com/busypeopleapp/server/commit/26c14c3922baab07600a2e7da4efb1bf0279413d))

### Fix

#### tooling
- check that cmd/ builds without leaking temporary binaries ([#10](https://github.com/busypeopleapp/server/issues/10)) ([66384b5](https://github.com/busypeopleapp/server/commit/66384b51b3af43ea21655935d822a560c9e392ef))

<a name="v1.2.1"></a>

## [v1.2.1] - 2026-12-19

### Docs

#### documentation
- changelog of v1.2.1 ([0000668](https://github.com/busypeopleapp/server/commit/0000668f01448ca21a620332d6412ea0b4741607))

### Fix

#### documentation
- drop co-editing steps abandoned without a snapshot ([#9](https://github.com/busypeopleapp/server/issues/9)) ([a0acb40](https://github.com/busypeopleapp/server/commit/a0acb4074f0b93b12298d979b73d4c66c35efebd))

#### foundation
- drop co-editing steps abandoned without a snapshot ([#9](https://github.com/busypeopleapp/server/issues/9)) ([a0acb40](https://github.com/busypeopleapp/server/commit/a0acb4074f0b93b12298d979b73d4c66c35efebd))

<a name="v1.2.0"></a>

## [v1.2.0] - 2026-12-19

### Docs

#### documentation
- changelog of v1.2.0 ([9e041f0](https://github.com/busypeopleapp/server/commit/9e041f04dc72a8c2fc2d60efd87d70d88f3099ea))
- AI-assisted contributions policy, pull request template and agent skill ([#5](https://github.com/busypeopleapp/server/issues/5)) ([1f6c89e](https://github.com/busypeopleapp/server/commit/1f6c89e65373cb81a4f6c4872a1ba5ea1e542354))

#### tooling
- AI-assisted contributions policy, pull request template and agent skill ([#5](https://github.com/busypeopleapp/server/issues/5)) ([1f6c89e](https://github.com/busypeopleapp/server/commit/1f6c89e65373cb81a4f6c4872a1ba5ea1e542354))
- list ai-contributions in the AGENTS.md skills table ([#7](https://github.com/busypeopleapp/server/issues/7)) ([59dc6c4](https://github.com/busypeopleapp/server/commit/59dc6c41d813ea9f66d2a1c5b66194187c3f584f))

### Feat

#### documentation
- a generated Go client of the REST API, pkg/api ([#8](https://github.com/busypeopleapp/server/issues/8)) ([becd6cf](https://github.com/busypeopleapp/server/commit/becd6cff994d92aff0d107612c16865fc6ac9f1a))

#### foundation
- a generated Go client of the REST API, pkg/api ([#8](https://github.com/busypeopleapp/server/issues/8)) ([becd6cf](https://github.com/busypeopleapp/server/commit/becd6cff994d92aff0d107612c16865fc6ac9f1a))
- hand a browser's sign-in to the desktop and mobile apps ([#6](https://github.com/busypeopleapp/server/issues/6)) ([ffab1c6](https://github.com/busypeopleapp/server/commit/ffab1c6d3ecf6c01676b1b7048008fe07fd784cb))

#### tooling
- a generated Go client of the REST API, pkg/api ([#8](https://github.com/busypeopleapp/server/issues/8)) ([becd6cf](https://github.com/busypeopleapp/server/commit/becd6cff994d92aff0d107612c16865fc6ac9f1a))

#### translations
- a generated Go client of the REST API, pkg/api ([#8](https://github.com/busypeopleapp/server/issues/8)) ([becd6cf](https://github.com/busypeopleapp/server/commit/becd6cff994d92aff0d107612c16865fc6ac9f1a))

<a name="v1.1.0"></a>

## [v1.1.0] - 2026-12-18

### Ci
- drop a GitLab mention ([#3](https://github.com/busypeopleapp/server/issues/3)) ([d7fd7c8](https://github.com/busypeopleapp/server/commit/d7fd7c8b877479854ed6498580bd1bb388d07609))

#### tooling
- authenticate the release bot by its client ID ([#1](https://github.com/busypeopleapp/server/issues/1)) ([774e6ca](https://github.com/busypeopleapp/server/commit/774e6cad21f4f6a67e069db6c49d1037ff5335bd))

### Docs

#### documentation
- changelog of v1.1.0 ([34cfdd1](https://github.com/busypeopleapp/server/commit/34cfdd106fe1d3ff6020516fdf494eea3cbc9d2c))
- logo, title and badges in the README ([#2](https://github.com/busypeopleapp/server/issues/2)) ([993fa34](https://github.com/busypeopleapp/server/commit/993fa34bbb01aa6a30e67f59d25728f6ba57cb9a))

### Feat

#### mcp
- images and files in pages, task descriptions and comments ([#4](https://github.com/busypeopleapp/server/issues/4)) ([3c2ef38](https://github.com/busypeopleapp/server/commit/3c2ef3899a70f5cf7eb5a93c193d7391a571bdfb))

<a name="v1.0.0"></a>

## v1.0.0 - 2026-12-18

### Docs

#### documentation
- changelog of v1.0.0 ([d82112a](https://github.com/busypeopleapp/server/commit/d82112a5f2733f7a3be3ef6fcd8c59ef670aeca8))

### Feat
- first version ([7fe8795](https://github.com/busypeopleapp/server/commit/7fe87955b737dc1214eaca547c0d8870862cb0af))

[Unreleased]: https://github.com/busypeopleapp/server/compare/v1.21.0...HEAD
[v1.21.0]: https://github.com/busypeopleapp/server/compare/v1.20.0...v1.21.0
[v1.20.0]: https://github.com/busypeopleapp/server/compare/v1.19.0...v1.20.0
[v1.19.0]: https://github.com/busypeopleapp/server/compare/v1.18.0...v1.19.0
[v1.18.0]: https://github.com/busypeopleapp/server/compare/v1.17.0...v1.18.0
[v1.17.0]: https://github.com/busypeopleapp/server/compare/v1.16.0...v1.17.0
[v1.16.0]: https://github.com/busypeopleapp/server/compare/v1.15.0...v1.16.0
[v1.15.0]: https://github.com/busypeopleapp/server/compare/v1.14.0...v1.15.0
[v1.14.0]: https://github.com/busypeopleapp/server/compare/v1.13.0...v1.14.0
[v1.13.0]: https://github.com/busypeopleapp/server/compare/v1.12.0...v1.13.0
[v1.12.0]: https://github.com/busypeopleapp/server/compare/v1.11.0...v1.12.0
[v1.11.0]: https://github.com/busypeopleapp/server/compare/v1.10.1...v1.11.0
[v1.10.1]: https://github.com/busypeopleapp/server/compare/v1.10.0...v1.10.1
[v1.10.0]: https://github.com/busypeopleapp/server/compare/v1.9.0...v1.10.0
[v1.9.0]: https://github.com/busypeopleapp/server/compare/v1.8.0...v1.9.0
[v1.8.0]: https://github.com/busypeopleapp/server/compare/v1.7.0...v1.8.0
[v1.7.0]: https://github.com/busypeopleapp/server/compare/v1.6.0...v1.7.0
[v1.6.0]: https://github.com/busypeopleapp/server/compare/v1.5.0...v1.6.0
[v1.5.0]: https://github.com/busypeopleapp/server/compare/v1.4.0...v1.5.0
[v1.4.0]: https://github.com/busypeopleapp/server/compare/v1.3.0...v1.4.0
[v1.3.0]: https://github.com/busypeopleapp/server/compare/v1.2.1...v1.3.0
[v1.2.1]: https://github.com/busypeopleapp/server/compare/v1.2.0...v1.2.1
[v1.2.0]: https://github.com/busypeopleapp/server/compare/v1.1.0...v1.2.0
[v1.1.0]: https://github.com/busypeopleapp/server/compare/v1.0.0...v1.1.0
