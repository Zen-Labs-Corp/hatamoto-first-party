# Directory forms

The four forms the directory kit ships through `kit.forms`. The JSON block at the end is the kit `forms[]` array, verbatim; the tables describe it. Every form stores submissions, keeps them 365 days, records no IP, has no captcha and sets no `notify_email` (the form notifies the site address). Every field `name` equals its `id`. No form has a file field. Append only once merged; never rename a slug.

## listing-enquiry

| Field | Type | Label | Required | Options |
|---|---|---|---|---|
| `name` | text | Name | yes | none |
| `email` | email | Email | yes | none |
| `phone` | phone | Phone | no | none |
| `message` | textarea | Message | yes | none |
| `newsletter` | checkbox | Send me occasional local updates | no | none |
| `consent` | consent | I agree to be contacted about this request | yes | none |

Same slug as realty's form, directory fields. Routed by the `listing-` prefix as an enquiry (listings contract section 18). `newsletter` is an opt-in checkbox, never pre-ticked.

## listing-report

| Field | Type | Label | Required | Options |
|---|---|---|---|---|
| `path` | hidden | Entry path | no | none |
| `reason` | select | What is wrong? | yes | `wrong_details`, `closed`, `duplicate`, `offensive`, `other` |
| `details` | textarea | Details | yes | none |
| `email` | email | Your email | no | none |

Routed by the `listing-` prefix as an enquiry of kind `report` (listings contract section 18). These are problem reports about an entry, not review reports: review reports use `POST /p/listings/r/report` and never this form. `path` is a hidden field with source `param` (param `entry`): the entry page links to `/report?entry=<path>` and the host fills the field from that param. Listings reads `path`, not the source path of the page, for kind `report`.

## contact

| Field | Type | Label | Required | Options |
|---|---|---|---|---|
| `name` | text | Name | yes | none |
| `email` | email | Email | yes | none |
| `message` | textarea | Message | yes | none |
| `consent` | consent | I agree to be contacted about this request | yes | none |

Plain site contact form, realty field ids plus `consent`.

## advertise

| Field | Type | Label | Required | Options |
|---|---|---|---|---|
| `name` | text | Name | yes | none |
| `email` | email | Email | yes | none |
| `org_name` | text | Business name | yes | none |
| `message` | textarea | Message | no | none |
| `consent` | consent | I agree to be contacted about this request | yes | none |

Sent from the advertise page. `org_name` is labelled "Business name".

## Kit forms array

```json
[
  {
    "slug": "listing-enquiry",
    "name": "Enquiry",
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. Your message has been sent.",
      "no_ip": true
    },
    "fields": [
      {
        "id": "name",
        "type": "text",
        "label": "Name",
        "name": "name",
        "required": true,
        "position": 0,
        "autocomplete": "name"
      },
      {
        "id": "email",
        "type": "email",
        "label": "Email",
        "name": "email",
        "required": true,
        "position": 1,
        "autocomplete": "email"
      },
      {
        "id": "phone",
        "type": "phone",
        "label": "Phone",
        "name": "phone",
        "required": false,
        "position": 2,
        "autocomplete": "tel"
      },
      {
        "id": "message",
        "type": "textarea",
        "label": "Message",
        "name": "message",
        "required": true,
        "position": 3
      },
      {
        "id": "newsletter",
        "type": "checkbox",
        "label": "Send me occasional local updates",
        "name": "newsletter",
        "required": false,
        "position": 4
      },
      {
        "id": "consent",
        "type": "consent",
        "label": "I agree to be contacted about this request",
        "name": "consent",
        "required": true,
        "link": "/privacy",
        "position": 5
      }
    ]
  },
  {
    "slug": "listing-report",
    "name": "Report a problem",
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. We will look into it.",
      "no_ip": true
    },
    "fields": [
      {
        "id": "path",
        "type": "hidden",
        "label": "Entry path",
        "name": "path",
        "required": false,
        "position": 0,
        "hidden": {
          "source": "param",
          "param": "entry"
        }
      },
      {
        "id": "reason",
        "type": "select",
        "label": "What is wrong?",
        "name": "reason",
        "required": true,
        "options": [
          {
            "label": "Wrong details",
            "value": "wrong_details"
          },
          {
            "label": "Closed or moved",
            "value": "closed"
          },
          {
            "label": "Duplicate entry",
            "value": "duplicate"
          },
          {
            "label": "Offensive content",
            "value": "offensive"
          },
          {
            "label": "Something else",
            "value": "other"
          }
        ],
        "position": 1
      },
      {
        "id": "details",
        "type": "textarea",
        "label": "Details",
        "name": "details",
        "required": true,
        "position": 2
      },
      {
        "id": "email",
        "type": "email",
        "label": "Your email",
        "name": "email",
        "required": false,
        "position": 3,
        "autocomplete": "email"
      }
    ]
  },
  {
    "slug": "contact",
    "name": "Contact us",
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. We will reply shortly.",
      "no_ip": true
    },
    "fields": [
      {
        "id": "name",
        "type": "text",
        "label": "Name",
        "name": "name",
        "required": true,
        "position": 0,
        "autocomplete": "name"
      },
      {
        "id": "email",
        "type": "email",
        "label": "Email",
        "name": "email",
        "required": true,
        "position": 1,
        "autocomplete": "email"
      },
      {
        "id": "message",
        "type": "textarea",
        "label": "Message",
        "name": "message",
        "required": true,
        "position": 2
      },
      {
        "id": "consent",
        "type": "consent",
        "label": "I agree to be contacted about this request",
        "name": "consent",
        "required": true,
        "link": "/privacy",
        "position": 3
      }
    ]
  },
  {
    "slug": "advertise",
    "name": "Advertise with us",
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. We will be in touch shortly.",
      "no_ip": true
    },
    "fields": [
      {
        "id": "name",
        "type": "text",
        "label": "Name",
        "name": "name",
        "required": true,
        "position": 0,
        "autocomplete": "name"
      },
      {
        "id": "email",
        "type": "email",
        "label": "Email",
        "name": "email",
        "required": true,
        "position": 1,
        "autocomplete": "email"
      },
      {
        "id": "org_name",
        "type": "text",
        "label": "Business name",
        "name": "org_name",
        "required": true,
        "position": 2,
        "autocomplete": "organization"
      },
      {
        "id": "message",
        "type": "textarea",
        "label": "Message",
        "name": "message",
        "required": false,
        "position": 3
      },
      {
        "id": "consent",
        "type": "consent",
        "label": "I agree to be contacted about this request",
        "name": "consent",
        "required": true,
        "link": "/privacy",
        "position": 4
      }
    ]
  }
]
```
