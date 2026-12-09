import type { ResourceLanguage } from "i18next";

import { deDE as account } from "./messages/areas/account/de-DE";
import { deDE as canvasA } from "./messages/areas/canvasA/de-DE";
import { deDE as canvasB } from "./messages/areas/canvasB/de-DE";
import { deDE as canvasC } from "./messages/areas/canvasC/de-DE";
import { deDE as canvasPage } from "./messages/areas/canvasPage/de-DE";
import { deDE as create } from "./messages/areas/create/de-DE";
import { deDE as drama } from "./messages/areas/drama/de-DE";
import { deDE as ecommerce } from "./messages/areas/ecommerce/de-DE";
import { deDE as home } from "./messages/areas/home/de-DE";
import { deDE as library } from "./messages/areas/library/de-DE";
import { deDE } from "./messages/de-DE";

/** 德语：公共目录 + 全部区域命名空间。 */
export const resources: ResourceLanguage = {
    translation: {
        ...deDE,
        home,
        create,
        library,
        account,
        canvasPage,
        canvasA,
        canvasB,
        canvasC,
        drama,
        ecommerce,
    },
};
