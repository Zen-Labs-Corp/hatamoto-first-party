# Realty kit forms

The `realty-kit` part pastes the JSON block below into `kit.json` `forms[]` verbatim and lists `kit.forms` in `requires`. `source_path` is supplied by core and is not a field. There are no hidden fields and no prefill (prefill would need `forms.prefill` in `requires`, which the kit does not list).

Every form stores submissions for 365 days (12 months), sends no confirmation email and sets no `notify_email`.

## `listing-enquiry` (Property enquiry)

| id | type | label | required | options |
|---|---|---|---|---|
| `name` | text | Name | yes | - |
| `email` | email | Email | yes | - |
| `phone` | phone | Phone | no | - |
| `message` | textarea | Message | no | - |
| `kind` | select | I would like to | yes | `viewing`, `info`, `offer` |
| `preferred_times` | text | Preferred times | no | - |
| `position` | select | Your position | no | `first_time`, `chain_free`, `selling`, `not_started`, `renting`, `investor` |

## `valuation` (Book a valuation)

| id | type | label | required | options |
|---|---|---|---|---|
| `address` | text | Property address | yes | - |
| `postcode` | text | Postcode | yes | - |
| `property_type` | select | Property type | no | `detached`, `semi_detached`, `terraced`, `flat`, `bungalow`, `land`, `commercial`, `other` |
| `bedrooms` | number | Bedrooms | no | - |
| `reason` | radio | I want to | yes | `sell`, `let`, `both` |
| `timing` | select | Timing | no | `asap`, `three_months`, `six_months`, `curious` |
| `name` | text | Name | yes | - |
| `email` | email | Email | yes | - |
| `phone` | phone | Phone | no | - |

## `contact` (Contact us)

| id | type | label | required | options |
|---|---|---|---|---|
| `name` | text | Name | yes | - |
| `email` | email | Email | yes | - |
| `phone` | phone | Phone | no | - |
| `message` | textarea | Message | yes | - |

## forms[] JSON

```json
[
  {
    "slug": "listing-enquiry",
    "name": "Property enquiry",
    "fields": [
      {
        "id": "name",
        "type": "text",
        "label": "Name",
        "name": "name",
        "required": true,
        "position": 0
      },
      {
        "id": "email",
        "type": "email",
        "label": "Email",
        "name": "email",
        "required": true,
        "position": 1
      },
      {
        "id": "phone",
        "type": "phone",
        "label": "Phone",
        "name": "phone",
        "required": false,
        "position": 2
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
        "id": "kind",
        "type": "select",
        "label": "I would like to",
        "name": "kind",
        "required": true,
        "options": [
          {
            "label": "Arrange a viewing",
            "value": "viewing"
          },
          {
            "label": "More information",
            "value": "info"
          },
          {
            "label": "Make an offer",
            "value": "offer"
          }
        ],
        "position": 4
      },
      {
        "id": "preferred_times",
        "type": "text",
        "label": "Preferred times",
        "name": "preferred_times",
        "required": false,
        "position": 5
      },
      {
        "id": "position",
        "type": "select",
        "label": "Your position",
        "name": "position",
        "required": false,
        "options": [
          {
            "label": "First-time buyer",
            "value": "first_time"
          },
          {
            "label": "Chain free",
            "value": "chain_free"
          },
          {
            "label": "Selling a home",
            "value": "selling"
          },
          {
            "label": "Need to sell",
            "value": "not_started"
          },
          {
            "label": "Renting",
            "value": "renting"
          },
          {
            "label": "Investor",
            "value": "investor"
          }
        ],
        "position": 6
      }
    ],
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. We will be in touch shortly."
    }
  },
  {
    "slug": "valuation",
    "name": "Book a valuation",
    "fields": [
      {
        "id": "address",
        "type": "text",
        "label": "Property address",
        "name": "address",
        "required": true,
        "position": 0
      },
      {
        "id": "postcode",
        "type": "text",
        "label": "Postcode",
        "name": "postcode",
        "required": true,
        "position": 1
      },
      {
        "id": "property_type",
        "type": "select",
        "label": "Property type",
        "name": "property_type",
        "required": false,
        "options": [
          {
            "label": "Detached",
            "value": "detached"
          },
          {
            "label": "Semi-detached",
            "value": "semi_detached"
          },
          {
            "label": "Terraced",
            "value": "terraced"
          },
          {
            "label": "Flat",
            "value": "flat"
          },
          {
            "label": "Bungalow",
            "value": "bungalow"
          },
          {
            "label": "Land",
            "value": "land"
          },
          {
            "label": "Commercial",
            "value": "commercial"
          },
          {
            "label": "Other",
            "value": "other"
          }
        ],
        "position": 2
      },
      {
        "id": "bedrooms",
        "type": "number",
        "label": "Bedrooms",
        "name": "bedrooms",
        "required": false,
        "position": 3
      },
      {
        "id": "reason",
        "type": "radio",
        "label": "I want to",
        "name": "reason",
        "required": true,
        "options": [
          {
            "label": "Sell",
            "value": "sell"
          },
          {
            "label": "Let",
            "value": "let"
          },
          {
            "label": "Sell or let",
            "value": "both"
          }
        ],
        "position": 4
      },
      {
        "id": "timing",
        "type": "select",
        "label": "Timing",
        "name": "timing",
        "required": false,
        "options": [
          {
            "label": "As soon as possible",
            "value": "asap"
          },
          {
            "label": "Within 3 months",
            "value": "three_months"
          },
          {
            "label": "Within 6 months",
            "value": "six_months"
          },
          {
            "label": "Just curious",
            "value": "curious"
          }
        ],
        "position": 5
      },
      {
        "id": "name",
        "type": "text",
        "label": "Name",
        "name": "name",
        "required": true,
        "position": 6
      },
      {
        "id": "email",
        "type": "email",
        "label": "Email",
        "name": "email",
        "required": true,
        "position": 7
      },
      {
        "id": "phone",
        "type": "phone",
        "label": "Phone",
        "name": "phone",
        "required": false,
        "position": 8
      }
    ],
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. We will arrange your valuation shortly.",
      "success_redirect_url": "/valuation-thanks"
    }
  },
  {
    "slug": "contact",
    "name": "Contact us",
    "fields": [
      {
        "id": "name",
        "type": "text",
        "label": "Name",
        "name": "name",
        "required": true,
        "position": 0
      },
      {
        "id": "email",
        "type": "email",
        "label": "Email",
        "name": "email",
        "required": true,
        "position": 1
      },
      {
        "id": "phone",
        "type": "phone",
        "label": "Phone",
        "name": "phone",
        "required": false,
        "position": 2
      },
      {
        "id": "message",
        "type": "textarea",
        "label": "Message",
        "name": "message",
        "required": true,
        "position": 3
      }
    ],
    "settings": {
      "store_submissions": true,
      "retention_days": 365,
      "enable_captcha": false,
      "confirmation_email": false,
      "success_message": "Thank you. We will reply shortly."
    }
  }
]
```

## Schema notes

- The entry field `contact` is titled "Agent": the listings plugin reads `contact` by default and a kit cannot set plugin settings, so the realty word lives in the field title.
- Status values: `available`, `under_offer`, `sold_stc`, `sold`, `let_agreed`, `let`, `withdrawn`. The archived ones are `sold` and `let`, the plugin default for `archived_statuses`. `withdrawn` is in the plugin default for `hidden_statuses`, so withdrawn entries drop out of search and of every builder source.
- `location_precision` defaults to `area` (a circle of about 500 m on the public map).
- The currency is GBP, the plugin default.
- The `property_type` options of the `valuation` form are the values of the `listing` schema enum.
