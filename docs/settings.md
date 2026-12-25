---
title: User Settings
nav_order: 5
has_children: false
---

# User Settings

## Language

Currently you can choose between **English** and **Deutsch** (German) for the application interface. The language change takes effect immediately. Your language preference is also used in the backend for email notifications (e.g., reminder emails). Backend messages (especially errors) always stay in English.


## Date Format

You can choose between the European (DD.MM.YYYY), US (MM/DD/YYYY), and ISO (YYYY-MM-DD) date format. This affects all date displays and also determines the expected input format when entering dates like birthdays.


## Appearance

Choose your preference between light mode and dark mode. This setting is stored locally in your browser and is not synced across devices.


## Custom Field Names

Define custom fields that appear on all your contacts for tracking information that doesn't fit into the standard contact fields. You can change the order of the custom fields, though they will always be displayed after the standard fields.



## Calendar Feed (ICS)

Under **Settings › Integrations** you can publish your birthdays and reminders as a calendar feed and subscribe to it from any calendar app (Google Calendar, Apple Calendar, Thunderbird, Outlook, ...). Changes in Meerkat show up the next time your calendar app refreshes the subscription, typically within a few hours.

1. Click **Create feed URL** and copy the URL. It is shown only once, because Meerkat stores just a hash of its secret token.
2. Add the URL to your calendar app as a subscription ("add calendar from URL").

The feed contains the birthdays the dashboard would list (repeating every year; archived and deceased contacts, your own contact and contacts outside your birthday filter are left out) and your open reminders (recurring reminders repeat at the same interval). It does not contain notes, activities or other contact details. The card shows when a calendar app last fetched the feed.

Anyone who has the URL can read the feed, without logging in. Keep it private. Meerkat does not write the URL to its own logs, but a reverse proxy in front of it records the full request path, token included, so protect those logs too. **New URL** replaces the secret and stops the old URL at once (give your calendar apps the new one); **Revoke feed** switches the feed off. The instance must be reachable from your calendar app, since the app fetches the feed itself.

Reminders are exported with their next date. A reminder set to recur from completion moves forward when you complete it, but the calendar repeats it at the fixed interval from that date, so the two can drift apart after a late completion. Monthly, quarterly and six-monthly reminders that start on the 29th to 31st fall on the last day of shorter months. A birthday on 29 February falls on 28 February in other years.


## Immich

Under **Settings › Integrations** you can connect your [Immich](https://immich.app) photo library, so contacts take their profile photo and birthday from the people Immich recognises in your photos, and notes and activities can take their image from your library.

1. In Immich, open **Account Settings › API Keys** and create a key with the permission `person.read`. Add `person.update` if Meerkat should write birthdays to Immich, and `asset.read` and `asset.view` to choose photos for notes and activities.
2. In Meerkat, enter the address of your Immich server and the key, and click **Connect**. The address must be reachable from the Meerkat server.
3. Click **Sync now**.

A sync links each contact to the Immich person of the same first and last name. It links only when exactly one contact and one person have that name; everyone else you link by hand with the Immich button on a contact's page. A linked contact without a photo gets the person's face picture, and one without a birthday gets the person's. Photos and birthdays you set in Meerkat are never overwritten: to replace a photo, choose **Use the Immich photo** on the contact. With **Write birthdays to Immich** on, an Immich person without a birthday gets the contact's; nothing else is changed in Immich.

Meerkat also syncs by itself once a day (the server's `IMMICH_SYNC_INTERVAL_HOURS`), so people you name in Immich later are picked up without a click. A link you remove by hand stays removed: later syncs do not link that contact by name again. **Open in Immich** on a linked contact shows the person's photos in Immich. **Change API key** stores a new key for the same server, for example after you replaced the key in Immich; the links stay. **Disconnect** removes the connection and the links; contacts keep their photos and birthdays.

With the connection in place, the image of a note or an activity can come from Immich: **Choose from Immich** next to **Attach image** shows the photos taken on the date of the note or activity. For a note on a contact that is linked to an Immich person, **Of this contact** shows the photos that person is in, and **Latest** the newest photos of the library. The photo you choose is copied into Meerkat, like one uploaded from disk: it stays when the photo is deleted in Immich or the connection is removed. A key made before this was possible lacks the two `asset` permissions; Immich lets you add them to the key under **Account Settings › API Keys**.

When Immich answers slowly, connecting, the list of people and linking a person give up after a few seconds with "the server did not answer in time" and change nothing; try again, or let the next sync do it, which waits longer.

## Export and Import Data

**Export Data** (Settings › Import & export) downloads everything in your account as one CSV file: contacts, relationships, activities, notes, life events, employment history, gifts and reminders, including custom fields. **Export Contacts as VCF** downloads your contacts as vCards, with profile photos, for use in other contact apps.

**Import Data** reads a CSV file made with Export Data back into the account you are signed in to. Use it to restore a backup, to move your data to another account, or to move it to another Meerkat instance.

1. Click **Import CSV** and choose the file.
2. Meerkat checks the file first and shows, for each kind of record, how many will be added, how many are already there and how many will be skipped. Nothing is saved yet.
3. Click **Import** to add the data.

What the import does:

- **Nothing is added twice.** A contact that matches one you already have (same email address, same first and last name, or same phone number) is not created again, and your existing contact is left unchanged. A relationship, activity, note, job, gift or reminder is only added if your account doesn't already have the same one, so importing the same file again adds nothing. A job added to a contact you already have as its current job also updates that contact's organization, department, job title and role, as adding it in the app does.
- **Links are kept.** Relationships, activities, notes, jobs, gifts and reminders are attached to the right contacts, including contacts that share a name. Notes without a contact (journal entries) stay without a contact.
- **Custom fields** in the file that your account doesn't have yet are added to your custom fields.
- **Reminders whose email was already sent** are not emailed again.
- **Problems are listed, not fatal.** A value that isn't valid, for example a malformed email address, is left out of that contact. A record that can't be imported at all is skipped. Each case is listed as a warning, with its row number in the file.

What does not come back exactly:

- Addresses are exported as a single line, so an imported address ends up entirely in the street field.
- A single email address, phone number, address, website or messaging handle that contains `; ` is split into two entries, because the export uses `; ` to separate entries. The same goes for a circle name that contains `;`.
- Profile photos, note and activity images and the completion history of reminders are not part of the export, so they cannot be restored. Use the VCF export to move profile photos.
- Contacts in the trash are not exported, and neither are their jobs or the gifts that are for no one else.
- A file exported before employment history and gifts were part of the export holds only each contact's current job, and no gifts.
