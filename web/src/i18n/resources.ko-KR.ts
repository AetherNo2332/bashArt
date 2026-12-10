import type { ResourceLanguage } from "i18next";

import { koKR as account } from "./messages/areas/account/ko-KR";
import { koKR as canvasA } from "./messages/areas/canvasA/ko-KR";
import { koKR as canvasB } from "./messages/areas/canvasB/ko-KR";
import { koKR as canvasC } from "./messages/areas/canvasC/ko-KR";
import { koKR as canvasPage } from "./messages/areas/canvasPage/ko-KR";
import { koKR as create } from "./messages/areas/create/ko-KR";
import { koKR as drama } from "./messages/areas/drama/ko-KR";
import { koKR as ecommerce } from "./messages/areas/ecommerce/ko-KR";
import { koKR as home } from "./messages/areas/home/ko-KR";
import { koKR as library } from "./messages/areas/library/ko-KR";
import { koKR } from "./messages/ko-KR";

/** 韩语：公共目录 + 全部区域命名空间。 */
export const resources: ResourceLanguage = {
    translation: {
        ...koKR,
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
